package engine

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store"
)

type RunStore interface {
	ReadRun(context.Context, store.RunKey) (store.Snapshot, error)
	UpdateRun(context.Context, store.RunKey, store.RunUpdate) error
}

// Dispatch is immutable. Resumption keeps the Node Run and its retry budget,
// but gets a fresh invocation ID to reject late notifications.
type Dispatch struct {
	ID        string
	Work      Work
	State     State
	Workspace string
	Resume    *store.WaitState
}

type Response struct {
	Result Result
	Wait   *store.WaitState
}

// Notification resumes a saved wait or reports a reconciled invocation.
type Notification struct {
	RunID, AttemptID string
	Resume           bool
	Response
}

// Scheduler has one owner per persisted Graph Run. Fork returns all copies
// in branch index order. Execute runs outside the checkpoint transaction.
type Scheduler struct {
	Store   RunStore
	Key     store.RunKey
	Graph   Graph
	Slots   int
	Root    string
	Fork    func(ctx context.Context, parent, id string, count int) ([]string, error)
	Execute func(context.Context, Dispatch) Response
	// Reconcile looks up a saved invocation without starting it. A nil response
	// leaves the slot reserved until a matching notification arrives.
	Reconcile func(context.Context, store.Attempt) *Response
}

func InitialState(g *GraphRun) (store.RunState, error) {
	data, err := json.Marshal(g)
	return store.RunState{Status: string(Ready), Data: data}, err
}

type checkpoint struct {
	store.Snapshot
	graph                 GraphRun
	counting, includeWait bool
}

func (c *checkpoint) latest(id string) store.Attempt {
	h := c.Attempts[id]
	if len(h) == 0 {
		return store.Attempt{}
	}
	return h[len(h)-1]
}

// Run reloads on startup, changes (including an empty notification), and
// worker returns. Unreconciled running attempts occupy slots until notified.
func (s Scheduler) Run(ctx context.Context, changes <-chan Notification) error {
	if s.Slots < 1 || s.Store == nil || s.Execute == nil {
		return errors.New("invalid scheduler configuration")
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	workers := map[string]context.CancelFunc{}
	done := make(chan Notification)
	var note Notification
	var copies []string
	checked := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		snap, err := s.Store.ReadRun(ctx, s.Key)
		if err != nil {
			return err
		}
		c := checkpoint{Snapshot: snap}
		if err = json.Unmarshal(snap.State.Data, &c.graph); err != nil {
			return err
		}
		now := time.Now()
		c.measure(s.Graph, now)
		if c.graph.Outcome() != "" {
			return nil
		}
		if changed, err := s.expire(ctx, &c, workers, now); changed {
			if err != nil && !errors.Is(err, store.ErrRunConflict) {
				return err
			}
			continue
		}
		if note.AttemptID == "" && s.Reconcile != nil {
			note = s.recover(ctx, &c, workers, checked)
			if note.AttemptID != "" {
				continue
			}
		}
		if note.AttemptID != "" {
			err = s.accept(ctx, &c, &note, &copies, workers[note.AttemptID] == nil)
			if errors.Is(err, store.ErrRunConflict) {
				continue
			}
			if err != nil {
				return err
			}
			note = Notification{}
			copies = nil
			continue
		}
		busy := c.reconcile(workers)

		if busy < s.Slots {
			if w, ok := c.graph.Take(now); ok {
				job, err := s.reserve(ctx, &c, w)
				if errors.Is(err, store.ErrRunConflict) {
					continue
				}
				if err != nil {
					return err
				}
				child, cancel := c.workerContext(ctx, w.Run.ID)
				workers[job.ID] = cancel
				go func() {
					var response Response
					if child.Err() == nil {
						response = s.Execute(child, job)
					}
					select {
					case done <- Notification{RunID: job.Work.Run.ID, AttemptID: job.ID, Response: response}:
					case <-ctx.Done():
					}
				}()
				continue
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.wake(now, busy < s.Slots):
		case note = <-done:
		case n, ok := <-changes:
			if !ok {
				changes = nil
			} else {
				note = n
			}
		}
	}
}

func (c *checkpoint) reconcile(workers map[string]context.CancelFunc) int {
	busy := 0
	active := map[string]bool{}
	for _, w := range c.graph.Pending {
		if w.Phase == Running || w.Phase == Cancelling {
			busy++
			if w.Phase == Running {
				active[c.latest(w.Run.ID).ID] = true
			}
		}
	}
	for id, cancel := range workers {
		if !active[id] {
			cancel()
			delete(workers, id)
		}
	}
	return busy
}

func (s Scheduler) reserve(ctx context.Context, c *checkpoint, w Work) (Dispatch, error) {
	path, err := s.path(c, w)
	if err != nil {
		return Dispatch{}, err
	}
	c.startTimers(s.Graph.Nodes[w.Run.NodeID], w, time.Now())
	job := Dispatch{ID: uuid.NewString(), Work: w, State: c.graph.State, Workspace: path}
	if wait, ok := c.State.Waits[w.Run.ID]; ok {
		job.Resume = &wait
		delete(c.State.Waits, w.Run.ID)
	}
	a := store.Attempt{NodeRunID: w.Run.ID, ID: job.ID, Status: store.AttemptRunning}
	return job, s.save(ctx, c, a, "attempt_started", nil)
}

func (s Scheduler) accept(ctx context.Context, c *checkpoint, n *Notification, copies *[]string, recovered bool) error {
	a := c.latest(n.RunID)
	if a.ID != n.AttemptID {
		return nil
	}
	for _, w := range c.graph.Pending {
		if w.Run.ID != n.RunID {
			continue
		}
		if n.Resume {
			if w.Phase != Waiting || a.Status != string(Waiting) {
				return nil
			}
			c.graph.SetWaiting(n.RunID, false)
			return s.save(ctx, c, a, "resume_requested", nil)
		}
		if a.Status != store.AttemptRunning || (w.Phase != Running && w.Phase != Cancelling) {
			return nil
		}
		if w.Phase == Running {
			node := c.State.Nodes[n.RunID]
			// A confirmed external completion must not turn into a retry
			// merely because reconciliation happened after the Action deadline.
			if exhausted(node.Remaining) || (!recovered && exhausted(node.ActionRemaining)) {
				n.Response = Response{Result: Result{At: c.State.MeasuredAt, Error: Timeout}}
			}
			if n.Wait == nil && node.Remaining != nil {
				c.setDeadline(n.RunID, c.State.MeasuredAt.Add(*node.Remaining))
			}
		}
		if n.Wait != nil && w.Phase == Running {
			c.graph.SetWaiting(n.RunID, true)
			if c.State.Waits == nil {
				c.State.Waits = map[string]store.WaitState{}
			}
			wait := *n.Wait
			if d := s.Graph.Nodes[w.Run.NodeID].WaitTimeout; d > 0 {
				end := c.State.MeasuredAt.Add(d)
				if wait.Deadline == nil || end.Before(*wait.Deadline) {
					wait.Deadline = &end
				}
			}
			c.State.Waits[n.RunID] = wait
			a.Status = string(Waiting)
			return s.save(ctx, c, a, "attempt_waiting", nil)
		}
		if n.Result.At.IsZero() {
			n.Result.At = c.State.MeasuredAt
		}
		change := c.graph.Complete(s.Graph, n.RunID, n.Result)
		if change.Copies > 0 {
			if err := s.prepare(ctx, c, w, change, copies); err != nil {
				return err
			}
		}
		if w.Phase == Cancelling {
			a.Status = "cancelled"
		} else {
			a.Status = string(change.State.Run.Status)
			data, err := json.Marshal(n.Result)
			if err != nil {
				return err
			}
			a.Result = data
		}
		return s.save(ctx, c, a, "attempt_finished", change.Events)
	}
	return nil
}
