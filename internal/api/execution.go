package api

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/store"
)

type execution struct {
	interrupt func()
	scheduler *engine.Scheduler
	cancel    context.CancelFunc
	done      chan struct{}
	err       error
}

type runs struct {
	mu     sync.Mutex
	active map[store.RunKey]*execution
}

func newRuns() *runs { return &runs{active: make(map[store.RunKey]*execution)} }

func (r *runs) close() {
	r.mu.Lock()
	jobs := r.active
	r.active = nil
	r.mu.Unlock()
	for _, job := range jobs {
		job.cancel()
	}
	for _, job := range jobs {
		<-job.done
	}
}

// Commit the public output and final status at the same event position.
type runStore struct {
	*store.Store
	plan *runPlan
}

func (db runStore) UpdateRun(ctx context.Context, key store.RunKey, u store.RunUpdate) error {
	if u.State.Status == string(engine.Succeeded) {
		var graph engine.GraphRun
		if err := json.Unmarshal(u.State.Data, &graph); err != nil {
			return err
		}
		output, err := db.plan.Publish(graph.State)
		if err != nil {
			u.State.Status = string(engine.Failed)
		} else {
			u.State.Data, err = json.Marshal(struct {
				*engine.GraphRun
				Output map[string]any
			}{&graph, output})
			if err != nil {
				return err
			}
		}
	}
	return db.Store.UpdateRun(ctx, key, u)
}

func (r *runs) launch(ctx context.Context, db runStore, s engine.Scheduler, def json.RawMessage, initial store.RunState) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil {
		return context.Canceled
	}
	if err := db.CreateRun(ctx, s.Key, def, initial, store.Event{Kind: "started"}); err != nil {
		return err
	}
	r.start(db, s)
	return nil
}

func (r *runs) start(db runStore, s engine.Scheduler) {
	s.Inbox = engine.NewHumanInbox()
	background, cancel := context.WithCancel(context.Background())
	job := &execution{scheduler: &s, cancel: cancel, done: make(chan struct{})}
	if hasAgent(db.plan.Graph) {
		request := make(chan struct{})
		job.interrupt = sync.OnceFunc(func() { close(request) })
		s.CancelRun = request
		s.CancelPending = make(chan struct{})
	}
	r.active[s.Key] = job
	s.Store = db
	go func() {
		defer cancel()
		if err := s.Run(background, nil); err != nil {
			status := "failed"
			if errors.Is(err, context.Canceled) {
				status = "cancelled"
			}
			r.mu.Lock()
			shutdown := r.active == nil
			r.mu.Unlock()
			preserve := false
			if shutdown && errors.Is(err, context.Canceled) {
				snap, readErr := db.ReadRun(context.Background(), s.Key)
				preserve = readErr != nil || pendingDecision(snap)
			}
			if !preserve {
				job.err = terminate(db.Store, s.Key, status)
			}
		}
		r.mu.Lock()
		delete(r.active, s.Key)
		close(job.done)
		r.mu.Unlock()
	}()
}

// Only the scheduler owner finalizes outstanding attempts, after dispatch stops.
func terminate(db *store.Store, key store.RunKey, status string) error {
	ctx := context.Background()
	for {
		snap, err := db.ReadRun(ctx, key)
		if err != nil {
			return err
		}
		switch snap.State.Status {
		case "succeeded", "failed", "cancelled":
			return nil
		}
		u := store.RunUpdate{ExpectedPosition: snap.Position, State: snap.State, Event: store.Event{Kind: status}}
		for id, h := range snap.Attempts {
			a := h[len(h)-1]
			if a.Status != store.AttemptRunning {
				continue
			}
			a.Status = status
			node := u.State.Nodes[id]
			node.Status = status
			u.State.Nodes[id] = node
			u.Attempt = &a
			u.Event.Kind = "attempt_" + status
			u.Event.Payload, _ = json.Marshal(map[string]string{"RunID": id, "AttemptID": a.ID})
			break
		}
		if u.Attempt == nil {
			u.State.Status = status
			u.State.Waits = nil
			var graph engine.GraphRun
			if err = json.Unmarshal(u.State.Data, &graph); err != nil {
				return err
			}
			graph.Pending = nil
			graph.State.CancelRequested = status == "cancelled"
			u.State.Data, err = json.Marshal(graph)
			if err != nil {
				return err
			}
			for id, n := range u.State.Nodes {
				if n.Status == "ready" || n.Status == "waiting" || n.Status == engine.WaitingRecovery {
					n.Status = status
					u.State.Nodes[id] = n
				}
			}
		}
		if err = db.UpdateRun(ctx, key, u); errors.Is(err, store.ErrRunConflict) {
			continue
		}
		if err != nil || u.Attempt == nil {
			return err
		}
	}
}

func (r *runs) cancel(ctx context.Context, key store.RunKey) error {
	r.mu.Lock()
	job := r.active[key]
	r.mu.Unlock()
	if job == nil {
		return nil
	}
	if job.interrupt != nil {
		job.interrupt()
	} else {
		job.cancel()
	}
	select {
	case <-job.scheduler.CancelPending:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-job.done:
		return job.err
	}
}
