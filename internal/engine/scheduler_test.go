package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

func checkScheduler(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newScheduler(t *testing.T, graph Graph, slots int) Scheduler {
	t.Helper()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	checkScheduler(t, err)
	t.Cleanup(func() { checkScheduler(t, db.Close()) })
	inst, err := db.Register(ctx, uuid.Must(uuid.NewV7()), t.TempDir())
	checkScheduler(t, err)
	key := store.RunKey{InstanceID: inst.ID, RunID: uuid.Must(uuid.NewV7())}
	state, err := InitialState(StartGraph("run", "start", nil))
	checkScheduler(t, err)
	definition, err := json.Marshal(graph)
	checkScheduler(t, err)
	checkScheduler(t, db.CreateRun(ctx, key, definition, state, store.Event{Kind: "created"}))
	root, err := workspace.Create(t.TempDir(), "instance", "run")
	checkScheduler(t, err)
	checkScheduler(t, os.WriteFile(filepath.Join(root.Path(), "input"), []byte("initial"), 0600))
	return Scheduler{Store: db, Key: key, Slots: slots, Graph: graph, Root: root.Path(),
		Fork: func(_ context.Context, parent, id string, count int) ([]string, error) {
			if parent != root.Path() {
				return nil, errors.New("wrong parent")
			}
			copies, err := root.Fork(id, count)
			var paths []string
			for _, w := range copies {
				paths = append(paths, w.Path())
			}
			return paths, err
		}}
}

func snapshot(t *testing.T, s Scheduler) store.Snapshot {
	t.Helper()
	snap, err := s.Store.ReadRun(t.Context(), s.Key)
	checkScheduler(t, err)
	return snap
}

type invocation struct {
	Dispatch
	reply chan Response
}

type harness struct {
	ctx     context.Context
	started chan invocation
	changes chan Notification
	done    chan error
}

func drive(t *testing.T, s Scheduler) *harness {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	h := &harness{ctx, make(chan invocation, 8), make(chan Notification), make(chan error, 1)}
	s.Execute = func(ctx context.Context, d Dispatch) Response {
		call := invocation{d, make(chan Response, 1)}
		h.started <- call
		select {
		case r := <-call.reply:
			return r
		case <-ctx.Done():
			return Response{}
		}
	}
	go func() { h.done <- s.Run(ctx, h.changes); close(h.done) }()
	t.Cleanup(func() {
		cancel()
		if err := <-h.done; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("scheduler shutdown: %v", err)
		}
	})
	return h
}

func (h *harness) next(t *testing.T) invocation {
	t.Helper()
	select {
	case job := <-h.started:
		return job
	case err := <-h.done:
		t.Fatalf("unexpected stop: %v", err)
	case <-h.ctx.Done():
		t.Fatal(h.ctx.Err())
	}
	return invocation{}
}

func (h *harness) notify(t *testing.T, n Notification) {
	t.Helper()
	select {
	case h.changes <- n:
	case <-h.ctx.Done():
		t.Fatal(h.ctx.Err())
	}
}

func TestSchedulerWaitResume(t *testing.T) {
	s := newScheduler(t, diamond(All), 1)
	h := drive(t, s)
	h.next(t).reply <- Response{}
	a := h.next(t)
	if a.Work.Run.NodeID != "a" {
		t.Fatal(a)
	}
	snap := snapshot(t, s)
	if len(snap.State.Branches) != 2 || snap.Attempts[a.Work.Run.ID][0].ID != a.ID {
		t.Fatal(snap)
	}
	for _, b := range snap.State.Branches {
		data, err := os.ReadFile(filepath.Join(b.Workspace, "input"))
		checkScheduler(t, err)
		if string(data) != "initial" {
			t.Fatal(b)
		}
	}
	a.reply <- Response{Wait: &store.WaitState{Kind: "approval"}}
	b := h.next(t)
	if b.Work.Run.NodeID != "b" || a.Workspace == b.Workspace {
		t.Fatal(b)
	}
	n := Notification{RunID: a.Work.Run.ID, AttemptID: a.ID, Resume: true}
	h.notify(t, n)
	h.notify(t, n) // processing continues even with the only slot occupied
	h.notify(t, Notification{})
	snap = snapshot(t, s)
	if snap.State.Nodes[n.RunID].Status != "ready" || len(snap.Attempts[n.RunID]) != 1 {
		t.Fatal(snap)
	}
	b.reply <- Response{}
	resumed := h.next(t)
	if resumed.Resume == nil || resumed.Resume.Kind != "approval" || resumed.ID == a.ID || resumed.Workspace != a.Workspace {
		t.Fatal(resumed)
	}
	pos := snapshot(t, s).Position
	n.Resume = false
	h.notify(t, n)
	h.notify(t, Notification{RunID: b.Work.Run.ID, AttemptID: b.ID})
	h.notify(t, Notification{})
	if snapshot(t, s).Position != pos {
		t.Fatal("stale or duplicate completion was saved")
	}
	resumed.reply <- Response{}
	join := h.next(t)
	if join.Work.Run.NodeID != "join" || join.Workspace != s.Root {
		t.Fatal(join)
	}
	join.reply <- Response{}
	checkScheduler(t, <-h.done)
	snap = snapshot(t, s)
	if snap.State.Status != "succeeded" || len(snap.State.Waits) != 0 {
		t.Fatal(snap)
	}
}

func TestSchedulerSlots(t *testing.T) {
	s := newScheduler(t, Graph{Nodes: map[string]Node{"start": edges("a", "b", "c")}}, 2)
	h := drive(t, s)
	h.next(t).reply <- Response{}
	first, second := h.next(t), h.next(t)
	h.notify(t, Notification{})
	snap := snapshot(t, s)
	if len(snap.Attempts) != 3 || len(snap.State.Branches) != 3 {
		t.Fatal(snap)
	}
	first.reply <- Response{}
	third := h.next(t)
	if third.Work.Run.NodeID != "c" {
		t.Fatal(third)
	}
	second.reply <- Response{}
	third.reply <- Response{}
	checkScheduler(t, <-h.done)
}

type rejectStore struct{ RunStore }

var errRejected = errors.New("save rejected")

func (rejectStore) UpdateRun(context.Context, store.RunKey, store.RunUpdate) error {
	return errRejected
}

func TestSchedulerSaveFailure(t *testing.T) {
	s := newScheduler(t, Graph{}, 1)
	s.Store = rejectStore{s.Store}
	var started atomic.Bool
	s.Execute = func(context.Context, Dispatch) Response { started.Store(true); return Response{} }
	if err := s.Run(t.Context(), nil); !errors.Is(err, errRejected) || started.Load() || snapshot(t, s).Position != 1 {
		t.Fatal(err)
	}
}

func TestSchedulerRetryAndCommand(t *testing.T) {
	s := newScheduler(t, Graph{Nodes: map[string]Node{"start": {Retry: RetryPolicy{MaxAttempts: 2, IntervalMS: 5}}}}, 1)
	s.Execute = func(ctx context.Context, d Dispatch) Response {
		if len(d.Work.Run.Attempts) == 0 {
			return Response{Result: Result{Error: Transient}}
		}
		values, err := workflow.NewValues(d.State.GraphRunID, nil, nil, nil)
		if err != nil {
			return Response{Result: Result{Error: Validation}}
		}
		r := (action.Executor{}).Run(ctx, action.Attempt{ID: d.ID, Workspace: d.Workspace, Values: values, Action: action.Definition{Type: "command", Command: "/bin/echo", Args: []string{"true"}}})
		return Response{Result: Result{Output: r.Output, Error: ErrorClass(r.Failure)}}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	checkScheduler(t, s.Run(ctx, nil))
	snap := snapshot(t, s)
	history := snap.Attempts["run/1"]
	if snap.State.Status != "succeeded" || len(history) != 2 || history[0].ID == history[1].ID {
		t.Fatal(snap)
	}
}

func TestSchedulerCancellation(t *testing.T) {
	graph := diamond(Any)
	graph.Joins["join"] = Join{Fork: "start", Type: Any, Remaining: CancelRemaining}
	s := newScheduler(t, graph, 2)
	h := drive(t, s)
	h.next(t).reply <- Response{}
	winner, other := h.next(t), h.next(t)
	winner.reply <- Response{}
	h.next(t).reply <- Response{}
	checkScheduler(t, <-h.done)
	snap := snapshot(t, s)
	if snap.State.Status != "succeeded" || snap.Attempts[other.Work.Run.ID][0].Status != "cancelled" {
		t.Fatal(snap)
	}
}

type conflictStore struct {
	RunStore
	rejected bool
}

func (s *conflictStore) UpdateRun(ctx context.Context, key store.RunKey, u store.RunUpdate) error {
	if !s.rejected && u.Event.Kind == "attempt_finished" {
		s.rejected = true
		return store.ErrRunConflict
	}
	return s.RunStore.UpdateRun(ctx, key, u)
}

func TestSchedulerReconcileAndConflict(t *testing.T) {
	s := newScheduler(t, Graph{Nodes: map[string]Node{"start": edges("a", "b")}}, 1)
	c := checkpoint{Snapshot: snapshot(t, s)}
	checkScheduler(t, json.Unmarshal(c.State.Data, &c.graph))
	job, err := s.reserve(t.Context(), &c, take(t, &c.graph, "start"))
	checkScheduler(t, err)
	s.Store = &conflictStore{RunStore: s.Store}
	fork := s.Fork
	count := 0
	s.Fork = func(ctx context.Context, parent, id string, n int) ([]string, error) {
		count++
		return fork(ctx, parent, id, n)
	}
	h := drive(t, s)
	h.notify(t, Notification{RunID: job.Work.Run.ID, AttemptID: "old"})
	h.notify(t, Notification{})
	if snapshot(t, s).Position != 2 {
		t.Fatal("unexpected write before reconciliation")
	}
	h.notify(t, Notification{RunID: job.Work.Run.ID, AttemptID: job.ID})
	for _, id := range []string{"a", "b"} {
		call := h.next(t)
		if call.Work.Run.NodeID != id {
			t.Fatal(call)
		}
		call.reply <- Response{}
	}
	checkScheduler(t, <-h.done)
	if count != 1 {
		t.Fatalf("fork called %d times", count)
	}
}
