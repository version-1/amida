package engine

import (
	"context"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/store"
	"testing"
	"testing/synctest"
	"time"
)

func TestLiveApprovalReleasesSlot(t *testing.T) {
	s := newScheduler(t, diamond(All), 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	other := make(chan struct{})
	s.Execute = func(ctx context.Context, d Dispatch) Response {
		switch d.Work.Run.NodeID {
		case "a":
			notify := codex.ApprovalWait(ctx)
			notify(1)
			select {
			case <-other:
			case <-ctx.Done():
				t.Error("independent path stalled")
			}
			notify(-1)
		case "b":
			snap, err := s.Store.ReadRun(ctx, s.Key)
			if err != nil {
				t.Error(err)
				return Response{}
			}
			waiting := false
			for _, n := range snap.State.Nodes {
				if n.NodeID == "a" && n.Status == store.WaitingApproval {
					waiting = true
				}
			}
			if !waiting {
				t.Error("approval not checkpointed")
			}
			close(other)
		}
		return Response{}
	}
	checkScheduler(t, s.Run(ctx, nil))
	for _, history := range snapshot(t, s).Attempts {
		if len(history) != 1 {
			t.Fatal("started another attempt", history)
		}
	}
}

func TestChildApprovalPausesAncestorTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		leaf := Graph{Start: "ask", Nodes: map[string]Node{"ask": {ActionTimeout: time.Second}}}
		graph := nested(leaf)
		graph.WorkflowTimeout = time.Second
		graph.Timeout = time.Second
		parent := graph.Nodes["start"]
		parent.Timeout = time.Second
		graph.Nodes["start"] = parent
		s, _ := persistentScheduler(t, graph)
		s.Execute = func(ctx context.Context, d Dispatch) Response {
			notify := codex.ApprovalWait(ctx)
			notify(1)
			time.Sleep(3 * time.Second)
			if ctx.Err() != nil {
				t.Error("child timed out during approval")
			}
			notify(-1)
			return Response{}
		}
		checkScheduler(t, s.Run(t.Context(), nil))
		result := savedGraph(t, s)
		if got := result.Outcome(); got != Succeeded {
			t.Fatal(got)
		}
	})
}

func TestRestoreMonitorClosesOldApprovals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, reopen := persistentScheduler(t, Graph{Nodes: map[string]Node{"start": {ActionTimeout: time.Second}}})
		s.Execute = func(ctx context.Context, d Dispatch) Response {
			codex.ApprovalWait(ctx)(2)
			<-ctx.Done()
			return Response{}
		}
		runUntilIdle(t, s)
		reopen()
		time.Sleep(10 * time.Second)
		start := time.Now()
		s.Reconcile = func(ctx context.Context, d Dispatch) (*Response, Monitor) {
			return nil, func() Response {
				select {
				case <-ctx.Done():
				case <-time.After(time.Minute):
					t.Error("stale approval paused the action")
				}
				return Response{}
			}
		}
		checkScheduler(t, s.Run(t.Context(), nil))
		snap := snapshot(t, *s)
		if time.Since(start) != time.Second || snap.State.Status != "failed" || len(snap.Attempts["run/1"]) != 1 {
			t.Fatal(time.Since(start), snap)
		}
	})
}
