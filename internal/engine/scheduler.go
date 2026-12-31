package engine

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/store"
)

type RunStore interface {
	ReadRun(context.Context, store.RunKey) (store.Snapshot, error)
	UpdateRun(context.Context, store.RunKey, store.RunUpdate) error
}

// Dispatch is immutable. Resumption keeps the Node Run and its retry budget,
// but gets a fresh invocation ID to reject late notifications.
type Dispatch struct {
	Node      Node
	ID        string
	Work      Work
	State     State
	Workspace string
	Resume    *store.WaitState
}

// Monitor follows an invocation confirmed to still be running.
type Monitor func() Response

type Response struct {
	AfterCommit func(context.Context) error
	Result      Result
	Wait        *store.WaitState
}

// Notification resumes a saved wait or reports a reconciled invocation.
type Notification struct {
	RunID, AttemptID string
	Resume           bool
	approvalDelta    int
	Response
}

// Scheduler has one owner per persisted Graph Run. Fork returns all copies
// in branch index order. Execute runs outside the checkpoint transaction.
type Scheduler struct {
	CancelRun     <-chan struct{}
	CancelPending chan struct{}
	Inbox         *HumanInbox
	Store         RunStore
	Key           store.RunKey
	Graph         Graph
	Slots         int
	Root          string
	Isolate       func(context.Context, string) (string, error)
	Fork          func(ctx context.Context, parent, id string, count int) ([]string, error)
	Execute       func(context.Context, Dispatch) Response
	// Reconcile looks up a saved invocation without starting it. A nil response
	// leaves the slot reserved until a matching notification arrives.
	Reconcile func(context.Context, Dispatch) (*Response, Monitor)
}

func InitialState(g *GraphRun) (store.RunState, error) {
	data, err := json.Marshal(g)
	return store.RunState{Status: string(Ready), Data: data}, err
}

type checkpoint struct {
	store.Snapshot
	graph       GraphRun
	active      *frame
	includeWait bool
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
	var replies <-chan answer
	var reply answer
	if s.Inbox != nil {
		if !s.Inbox.started.CompareAndSwap(false, true) {
			return errors.New("human inbox already used")
		}
		replies = s.Inbox.answers
		defer func() {
			if reply.result != nil {
				reply.result <- ErrNotPending
			}
			close(s.Inbox.done)
		}()
	}
	ctx, stop := context.WithCancel(ctx)
	var group sync.WaitGroup
	defer group.Wait()
	defer stop()
	workers := map[string]context.CancelFunc{}
	done := make(chan Notification)
	var note Notification
	var copies []string
	childCopies := map[string][]string{}
	checked := map[string]bool{}
	cancelRun := s.CancelRun
	cancelling := false
loop:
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
		if c.graph.Outcome() != "" {
			return nil
		}
		select {
		case <-cancelRun:
			cancelRun = nil
			cancelling = true
		default:
		}
		if cancelling && !c.graph.UserCancelled {
			c.graph.UserCancelled = true
			c.graph.State.CancelRequested = true
			kept := c.graph.Pending[:0]
			for _, w := range c.graph.Pending {
				if w.Phase == Running {
					w.Phase = Cancelling
				}
				wait := c.State.Waits[w.Run.ID]
				var r Recovery
				held := w.Phase == Waiting && wait.Kind == WaitingRecovery && json.Unmarshal(wait.Data, &r) == nil && r.Decision != "retry"
				if w.Phase == Cancelling || held {
					kept = append(kept, w)
				}
			}
			c.graph.Pending = kept
			err = s.save(ctx, &c, store.Attempt{}, "run_interrupt_requested", nil)
			if err != nil && !errors.Is(err, store.ErrRunConflict) {
				return err
			}
			continue
		}
		frames, err := c.frames(s, now)
		if err != nil {
			return err
		}
		for _, f := range frames {
			if changed, err := f.advance(ctx, &c, workers, now, childCopies); changed {
				if err != nil && !errors.Is(err, store.ErrRunConflict) {
					return err
				}
				continue loop
			}
		}
		if reply.result != nil {
			for _, f := range frames {
				c.active = f
				err = f.respond(ctx, &c, reply, &copies)
				if !errors.Is(err, ErrNotPending) {
					break
				}
			}
			if errors.Is(err, store.ErrRunConflict) {
				continue
			}
			reply.result <- err
			reply = answer{}
			copies = nil
			continue
		}
		if note.AttemptID == "" {
			for _, f := range frames {
				c.active = f
				note = f.humanWait(&c)
				if note.AttemptID != "" {
					break
				}
			}
		}
		if note.AttemptID == "" && s.Reconcile != nil {
			for _, f := range frames {
				c.active = f
				var checkedAttempt bool
				note, checkedAttempt = f.recover(ctx, &c, workers, checked, done, &group)
				// Reconciliation may block. Recompute budgets and cancel expired
				// monitors before admitting any new dispatch.
				if checkedAttempt {
					continue loop
				}
			}
			// From here on all invocations belong to this scheduler.
			s.Reconcile = nil
		}
		if note.AttemptID != "" {
			if note.AfterCommit != nil {
				// Closing approvals may synchronously notify this loop.
				if cancel := workers[note.AttemptID]; cancel != nil {
					cancel()
				}
			}
			for _, f := range frames {
				c.active = f
				err = f.accept(ctx, &c, &note, &copies, workers[note.AttemptID] == nil)
				if errors.Is(err, store.ErrRunConflict) {
					continue loop
				}
				if err != nil {
					return err
				}
			}
			note = Notification{}
			copies = nil
			continue
		}
		busy := c.reconcile(frames, workers)
		if cancelling && busy == 0 && s.CancelPending != nil {
			close(s.CancelPending)
			s.CancelPending = nil
		}
		var next time.Time
		for _, f := range frames {
			c.active = f
			if at := c.wake(now, busy < s.Slots); !at.IsZero() && (next.IsZero() || at.Before(next)) {
				next = at
			}
			if busy < s.Slots {
				if w, ok := f.run.Take(now); ok {
					job, err := f.reserve(ctx, &c, w)
					if errors.Is(err, store.ErrRunConflict) {
						continue loop
					}
					if err != nil {
						return err
					}
					if job.Node.Child != nil || job.Node.Human != nil {
						continue loop
					}
					child, cancel := c.invocationContext(ctx, job, done)
					workers[job.ID] = cancel
					watch(ctx, &group, done, job, func() Response {
						if child.Err() != nil {
							return Response{}
						}
						return s.Execute(child, job)
					})
					continue loop
				}
			}
		}
		var wake <-chan time.Time
		if !next.IsZero() {
			wake = time.After(time.Until(next))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-cancelRun:
			cancelRun = nil
			cancelling = true
		case reply = <-replies:
		case <-wake:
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

func (c *checkpoint) invocationContext(ctx context.Context, job Dispatch, done chan<- Notification) (context.Context, context.CancelFunc) {
	child, cancel := c.workerContext(ctx, job.Work.Run.ID)
	return codex.WithApprovalWait(child, func(delta int) {
		select {
		case done <- Notification{RunID: job.Work.Run.ID, AttemptID: job.ID, approvalDelta: delta}:
		case <-child.Done():
		}
	}), cancel
}

func watch(ctx context.Context, group *sync.WaitGroup, done chan<- Notification, job Dispatch, monitor Monitor) {
	group.Go(func() {
		response := monitor()
		select {
		case done <- Notification{RunID: job.Work.Run.ID, AttemptID: job.ID, Response: response}:
		case <-ctx.Done():
		}
	})
}

func (c *checkpoint) reconcile(frames []*frame, workers map[string]context.CancelFunc) int {
	busy := 0
	active := map[string]bool{}
	for _, f := range frames {
		for _, w := range f.run.Pending {
			if w.Child != nil {
				continue
			}
			if w.Phase == Running || w.Phase == Cancelling {
				if c.State.Nodes[w.Run.ID].Status != store.WaitingApproval {
					busy++
				}
				if w.Phase == Running {
					active[c.latest(w.Run.ID).ID] = true
				}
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
	job := Dispatch{ID: uuid.NewString(), Work: w, Node: s.Graph.Nodes[w.Run.NodeID], State: c.current().State, Workspace: path}
	if wait, ok := c.State.Waits[w.Run.ID]; ok {
		job.Resume = &wait
		delete(c.State.Waits, w.Run.ID)
	}
	if job.Node.Child != nil {
		child, err := s.startChild(ctx, job)
		if err != nil {
			return Dispatch{}, err
		}
		for i, item := range c.current().Pending {
			if item.Run.ID == w.Run.ID {
				c.current().Pending[i].Child = child
			}
		}
	}
	a := store.Attempt{NodeRunID: w.Run.ID, ID: job.ID, Status: store.AttemptRunning}
	return job, s.save(ctx, c, a, "attempt_started", nil)
}

func (s Scheduler) accept(ctx context.Context, c *checkpoint, n *Notification, copies *[]string, recovered bool) error {
	a := c.latest(n.RunID)
	if a.ID != n.AttemptID {
		return nil
	}
	for i, w := range c.current().Pending {
		if w.Child != nil || w.Run.ID != n.RunID {
			continue
		}
		if n.approvalDelta != 0 && w.Phase != Running {
			return nil
		}
		if n.approvalDelta != 0 && w.Phase == Running && a.Status == store.AttemptRunning {
			node := c.State.Nodes[n.RunID]
			node.Approvals = max(0, node.Approvals+n.approvalDelta)
			c.State.Nodes[n.RunID] = node
			kind := "waiting_approval"
			if node.Approvals == 0 {
				kind = "approval_closed"
			}
			return s.save(ctx, c, a, kind, nil)
		}
		if n.Resume {
			if kind := c.State.Waits[n.RunID].Kind; kind == store.HumanApproval || kind == WaitingRecovery {
				return nil
			}
			if w.Phase != Waiting || a.Status != string(Waiting) {
				return nil
			}
			c.current().SetWaiting(n.RunID, false)
			return s.save(ctx, c, a, "resume_requested", nil)
		}
		if a.Status != store.AttemptRunning || (w.Phase != Running && w.Phase != Cancelling) {
			return nil
		}
		if w.Phase == Running {
			node := c.State.Nodes[n.RunID]
			// A confirmed external completion must not turn into a retry
			// merely because reconciliation happened after the Action deadline.
			if (n.Wait == nil || n.Wait.Kind != WaitingRecovery) && (exhausted(node.Remaining) || (!recovered && exhausted(node.ActionRemaining))) {
				n.Result = Result{At: c.State.MeasuredAt, Error: Timeout}
			}
			if n.Wait == nil && node.Remaining != nil {
				c.setDeadline(n.RunID, c.State.MeasuredAt.Add(*node.Remaining))
			}
		}
		if n.Wait != nil && (w.Phase == Running || n.Wait.Kind == WaitingRecovery) {
			c.current().Pending[i].Phase = Waiting
			if c.State.Waits == nil {
				c.State.Waits = map[string]store.WaitState{}
			}
			wait := *n.Wait
			if d := s.Graph.Nodes[w.Run.NodeID].WaitTimeout; d > 0 && wait.Kind != WaitingRecovery {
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
		change := c.current().Complete(s.Graph, n.RunID, n.Result)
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
		if err := s.save(ctx, c, a, "attempt_finished", change.Events); err != nil {
			return err
		}
		if n.AfterCommit != nil {
			return n.AfterCommit(context.WithoutCancel(ctx))
		}
		return nil
	}
	return nil
}
