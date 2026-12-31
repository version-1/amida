package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store"
)

func persistentScheduler(t *testing.T, g Graph) (*Scheduler, func()) {
	dir := t.TempDir()
	db, err := store.Open(t.Context(), dir)
	checkScheduler(t, err)
	inst, err := db.Register(t.Context(), uuid.Must(uuid.NewV7()), t.TempDir())
	checkScheduler(t, err)
	key := store.RunKey{InstanceID: inst.ID, RunID: uuid.Must(uuid.NewV7())}
	state, err := InitialState(StartGraph("run", "start", nil))
	checkScheduler(t, err)
	checkScheduler(t, db.CreateRun(t.Context(), key, []byte("{}"), state, store.Event{Kind: "created"}))
	s := &Scheduler{Graph: g, Slots: 1, Store: db, Key: key}
	t.Cleanup(func() { checkScheduler(t, db.Close()) })
	return s, func() {
		checkScheduler(t, db.Close())
		db, err = store.Open(t.Context(), dir)
		checkScheduler(t, err)
		s.Store = db
	}
}

func runUntilIdle(t *testing.T, s *Scheduler) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, nil) }()
	synctest.Wait()
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRestoreRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, reopen := persistentScheduler(t, Graph{Nodes: map[string]Node{"start": {Timeout: 10 * time.Second, ActionTimeout: time.Second, Retry: RetryPolicy{MaxAttempts: 2, IntervalMS: 5000}}}})
		start := time.Now()
		s.Execute = func(context.Context, Dispatch) Response { return Response{Result: Result{Error: Transient}} }
		runUntilIdle(t, s)
		time.Sleep(3 * time.Second)
		reopen()
		s.Execute = func(ctx context.Context, d Dispatch) Response {
			end, _ := ctx.Deadline()
			if time.Since(start) != 5*time.Second || end.Sub(start) != 6*time.Second {
				t.Errorf("retry at %v, deadline %v", time.Now(), end)
			}
			return Response{}
		}
		checkScheduler(t, s.Run(t.Context(), nil))
		snap := snapshot(t, *s)
		if snap.State.Status != "succeeded" || len(snap.Attempts["run/1"]) != 2 || *snap.State.Nodes["run/1"].Remaining != 5*time.Second {
			t.Fatal(snap)
		}
	})
}

func savedGraph(t *testing.T, s *Scheduler) GraphRun {
	var g GraphRun
	checkScheduler(t, json.Unmarshal(snapshot(t, *s).State.Data, &g))
	return g
}

func TestRestoreHumanWait(t *testing.T) {
	for _, tc := range []struct {
		name    string
		include bool
		scope   string
		elapsed time.Duration
	}{
		{"pause", false, "", 8 * time.Second},
		{"include", true, "workflow", 5 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, reopen := persistentScheduler(t, Graph{IncludeHumanWait: tc.include, WorkflowTimeout: 5 * time.Second, Timeout: 5 * time.Second, Nodes: map[string]Node{"start": {Timeout: 5 * time.Second, ActionTimeout: 5 * time.Second, WaitTimeout: 8 * time.Second}}})
				start := time.Now()
				s.Execute = func(context.Context, Dispatch) Response { return Response{Wait: &store.WaitState{Kind: "approval"}} }
				runUntilIdle(t, s)
				time.Sleep(3 * time.Second)
				reopen()
				checkScheduler(t, s.Run(t.Context(), nil))
				g := savedGraph(t, s)
				if g.Expired != tc.scope || time.Since(start) != tc.elapsed || g.Outcome() != Failed || len(snapshot(t, *s).State.Waits) != 0 {
					t.Fatal(g)
				}
				if !tc.include && g.State.Run.Attempts[0].Error != WaitTimeout {
					t.Fatal(g)
				}
			})
		})
	}
}

func TestWaitOtherPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := diamond(All)
		g.WorkflowTimeout = 10 * time.Second
		g.Timeout = 8 * time.Second
		g.Nodes["a"] = Node{Timeout: 4 * time.Second, ActionTimeout: 3 * time.Second, Edges: g.Nodes["a"].Edges}
		s, reopen := persistentScheduler(t, g)
		s.Fork = func(context.Context, string, string, int) ([]string, error) { return []string{"a", "b"}, nil }
		s.Execute = func(ctx context.Context, d Dispatch) Response {
			switch d.Work.Run.NodeID {
			case "a":
				if d.Resume == nil {
					return Response{Wait: &store.WaitState{Kind: "human"}}
				}
				end, _ := ctx.Deadline()
				if time.Until(end) != 3*time.Second {
					t.Errorf("remaining %v", time.Until(end))
				}
			case "b":
				time.Sleep(2 * time.Second)
			}
			return Response{}
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- s.Run(ctx, nil) }()
		time.Sleep(12 * time.Second)
		cancel()
		if !errors.Is(<-done, context.Canceled) {
			t.Fatal("unexpected stop")
		}
		reopen()
		snap := snapshot(t, *s)
		if *snap.State.Remaining != 8*time.Second || *snap.State.GraphRemaining != 6*time.Second {
			t.Fatal(snap)
		}
		changes := make(chan Notification, 1)
		for id := range snap.State.Waits {
			changes <- Notification{RunID: id, AttemptID: snap.Attempts[id][0].ID, Resume: true}
		}
		checkScheduler(t, s.Run(t.Context(), changes))
		if final := savedGraph(t, s); final.Outcome() != Succeeded {
			t.Fatal(snapshot(t, *s))
		}
	})
}

func TestRestoreUnknownAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, reopen := persistentScheduler(t, Graph{Nodes: map[string]Node{"start": {ActionTimeout: time.Second, Retry: RetryPolicy{MaxAttempts: 2}}}})
		calls := 0
		s.Execute = func(ctx context.Context, d Dispatch) Response { calls++; <-ctx.Done(); return Response{} }
		runUntilIdle(t, s)
		reopen()
		first := snapshot(t, *s).Attempts["run/1"][0]
		time.Sleep(2 * time.Second)
		checks := 0
		s.Reconcile = func(aCtx context.Context, a Dispatch) (*Response, Monitor) {
			checks++
			if a.ID != first.ID {
				t.Error(a)
			}
			return nil, nil
		}
		runUntilIdle(t, s)
		if calls != 1 || checks != 1 || snapshot(t, *s).Attempts["run/1"][0].Status != "running" {
			t.Fatal(calls, checks)
		}
		reopen()
		s.Reconcile = func(context.Context, Dispatch) (*Response, Monitor) {
			return &Response{Result: Result{Output: "already written"}}, nil
		}
		checkScheduler(t, s.Run(t.Context(), nil))
		if calls != 1 || snapshot(t, *s).State.Status != "succeeded" {
			t.Fatal("replayed confirmed effect")
		}
	})
}

func TestDeadlineCancellation(t *testing.T) {
	for _, scope := range []string{"graph", "node", "action"} {
		t.Run(scope, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				node := Node{ActionTimeout: time.Second, Retry: RetryPolicy{MaxAttempts: 2}}
				graph := Graph{Nodes: map[string]Node{}}
				if scope != "action" {
					node.Timeout = time.Second
				}
				if scope == "graph" {
					graph.Timeout = time.Second
				}
				graph.Nodes["start"] = node
				s, _ := persistentScheduler(t, graph)
				calls := 0
				s.Execute = func(ctx context.Context, d Dispatch) Response {
					calls++
					if calls == 1 {
						<-ctx.Done()
					}
					return Response{}
				}
				checkScheduler(t, s.Run(t.Context(), nil))
				g := savedGraph(t, s)
				if scope == "action" {
					if calls != 2 || g.Outcome() != Succeeded {
						t.Fatal(g)
					}
				} else if calls != 1 || g.Outcome() != Failed || (scope == "graph" && g.Expired != "graph") {
					t.Fatal(g)
				}
			})
		})
	}
}

func TestRestoreExpiredBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, reopen := persistentScheduler(t, Graph{Nodes: map[string]Node{"start": {Timeout: 3 * time.Second, Retry: RetryPolicy{MaxAttempts: 2, IntervalMS: 2000}}}})
		calls := 0
		s.Execute = func(context.Context, Dispatch) Response { calls++; return Response{Result: Result{Error: Transient}} }
		runUntilIdle(t, s)
		time.Sleep(3 * time.Second)
		reopen()
		checkScheduler(t, s.Run(t.Context(), nil))
		g := savedGraph(t, s)
		if calls != 1 || g.Outcome() != Failed || len(g.State.Run.Attempts) != 1 || !g.State.Run.RetryAt.IsZero() {
			t.Fatal(g)
		}
	})
}

func TestRestoreExpiredMonitor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, reopen := persistentScheduler(t, Graph{Nodes: map[string]Node{"start": {ActionTimeout: time.Second}}})
		s.Execute = func(ctx context.Context, d Dispatch) Response { <-ctx.Done(); return Response{} }
		runUntilIdle(t, s)
		reopen()
		time.Sleep(2 * time.Second)
		s.Reconcile = func(ctx context.Context, d Dispatch) (*Response, Monitor) {
			return nil, func() Response {
				select {
				case <-ctx.Done():
				case <-time.After(time.Minute):
					t.Error("expired monitor not cancelled")
				}
				return Response{}
			}
		}
		checkScheduler(t, s.Run(t.Context(), nil))
		snap := snapshot(t, *s)
		if snap.State.Status != "failed" || len(snap.Attempts["run/1"]) != 1 {
			t.Fatal(snap)
		}
	})
}
