package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/version-1/amida/internal/codex"
)

func TestRunInterruptWaitsForConfirmation(t *testing.T) {
	for _, unknown := range []bool{true, false} {
		s := newScheduler(t, Graph{Nodes: map[string]Node{"start": {}}}, 1)
		request := make(chan struct{})
		s.CancelRun = request
		s.CancelPending = make(chan struct{})
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		committed := make(chan struct{})
		s.Execute = func(child context.Context, d Dispatch) Response {
			close(request)
			<-child.Done()
			if unknown {
				wait, _ := (Recovery{AttemptID: d.ID, ThreadID: "thread", TurnID: "turn", Stopped: true}).Wait()
				return Response{Wait: wait}
			}
			return Response{AfterCommit: func(context.Context) error { close(committed); return nil }}
		}
		done := make(chan error, 1)
		go func() { done <- s.Run(ctx, nil) }()
		select {
		case <-s.CancelPending:
			snap := snapshot(t, s)
			if !unknown || len(snap.State.Waits) != 1 || snap.State.Status == "cancelled" {
				t.Fatal(snap)
			}
			for id := range snap.State.Waits {
				if _, err := DecideRecovery(ctx, s.Store, s.Key, id, snap.Attempts[id][0].ID, "retry"); !errors.Is(err, ErrRecovery) {
					t.Fatal("retry after cancellation", err)
				}
			}
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		case err := <-done:
			if err != nil || unknown || snapshot(t, s).State.Status != "cancelled" {
				t.Fatal(err, unknown)
			}
			select {
			case <-committed:
			default:
				t.Fatal("terminal cleanup skipped")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		cancel()
	}
}

func TestCompletionClosesOutstandingApproval(t *testing.T) {
	s := newScheduler(t, Graph{Nodes: map[string]Node{"start": {}}}, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	s.Execute = func(child context.Context, d Dispatch) Response {
		notify := codex.ApprovalWait(child)
		notify(1)
		return Response{AfterCommit: func(context.Context) error { notify(-1); return nil }}
	}
	checkScheduler(t, s.Run(ctx, nil))
	if ctx.Err() != nil {
		t.Fatal("completion blocked on approval notification")
	}
}

func TestManualRecoveryDecision(t *testing.T) {
	for _, choice := range []string{"retry", "fail", "cancel"} {
		t.Run(choice, func(t *testing.T) {
			s := newScheduler(t, diamond(All), 1)
			h := drive(t, s)
			h.next(t).reply <- Response{}
			a := h.next(t)
			node := a.Work.Run.ID
			r := Recovery{AttemptID: a.ID, ThreadID: "thread", TurnID: "turn", Stopped: choice == "retry"}
			wait, err := r.Wait()
			checkScheduler(t, err)
			a.reply <- Response{Wait: wait}
			other := h.next(t)
			if other.Work.Run.NodeID != "b" {
				t.Fatal("unrelated branch blocked")
			}
			if !r.Stopped {
				if _, err := DecideRecovery(t.Context(), s.Store, s.Key, node, a.ID, "retry"); !errors.Is(err, ErrRecovery) {
					t.Fatal(err)
				}
			}
			before := snapshot(t, s)
			if before.State.Nodes[node].Status != WaitingRecovery {
				t.Fatal("missing recovery status")
			}
			h.notify(t, Notification{RunID: node, AttemptID: a.ID, Resume: true})
			h.notify(t, Notification{})
			if snapshot(t, s).Position != before.Position {
				t.Fatal("generic resume bypassed recovery")
			}
			got, err := DecideRecovery(t.Context(), s.Store, s.Key, node, a.ID, choice)
			checkScheduler(t, err)
			if got.Impact == "" || got.Decision != choice {
				t.Fatal(got)
			}
			if _, err := DecideRecovery(t.Context(), s.Store, s.Key, node, a.ID, "fail"); !errors.Is(err, ErrRecovery) {
				t.Fatal(err)
			}
			after := snapshot(t, s)
			if after.Position < before.Position+1 || len(after.Attempts[node]) != 1 {
				t.Fatal(after)
			}
			h.notify(t, Notification{})
			h.notify(t, Notification{})
			expected := map[string]string{"fail": "failed", "cancel": "cancelled", "retry": "ready"}[choice]
			if got := snapshot(t, s).State.Nodes[node].Status; got != expected {
				t.Fatalf("status %s, want %s", got, expected)
			}
			if choice != "retry" && snapshot(t, s).Attempts[node][0].Status != expected {
				t.Fatal("attempt left waiting")
			}
			if choice == "retry" {
				other.reply <- Response{}
				next := h.next(t)
				if next.ID == a.ID || next.Workspace != a.Workspace || next.Resume == nil || next.Work.Run.ID != node {
					t.Fatal("retry lost invocation context")
				}
			}
		})
	}
}

func TestRestartAfterManualRetryDecision(t *testing.T) {
	for _, queued := range []bool{false, true} {
		s := newScheduler(t, Graph{Nodes: map[string]Node{"start": {}}}, 1)
		s.Execute = func(context.Context, Dispatch) Response { t.Error("unexpected dispatch"); return Response{} }
		c := checkpoint{Snapshot: snapshot(t, s)}
		checkScheduler(t, json.Unmarshal(c.State.Data, &c.graph))
		job, err := s.reserve(t.Context(), &c, take(t, &c.graph, "start"))
		checkScheduler(t, err)
		id := job.Work.Run.ID
		wait, err := (Recovery{AttemptID: job.ID, ThreadID: "thread", TurnID: "turn", Stopped: true}).Wait()
		checkScheduler(t, err)
		c.Snapshot = snapshot(t, s)
		note := Notification{RunID: id, AttemptID: job.ID, Response: Response{Wait: wait}}
		checkScheduler(t, s.accept(t.Context(), &c, &note, nil, true))
		_, err = DecideRecovery(t.Context(), s.Store, s.Key, id, job.ID, "retry")
		checkScheduler(t, err)
		c.Snapshot = snapshot(t, s)
		if queued {
			_, err = s.applyRecovery(t.Context(), &c, time.Now(), nil)
			checkScheduler(t, err)
			c.Snapshot = snapshot(t, s)
		}
		checkScheduler(t, InvalidateRetryInput(t.Context(), s.Store, s.Key, c.Snapshot, c.graph))
		got := snapshot(t, s)
		r, err := PendingRecovery(got, id, job.ID)
		checkScheduler(t, err)
		if !r.InputUnavailable || got.State.Nodes[id].Status != WaitingRecovery || len(got.Attempts[id]) != 1 {
			t.Fatal(got)
		}
		_, err = DecideRecovery(t.Context(), s.Store, s.Key, id, job.ID, "fail")
		checkScheduler(t, err)
		checkScheduler(t, s.Run(t.Context(), nil))
		if snapshot(t, s).State.Status != "failed" {
			t.Fatal("retry dispatched without original input")
		}
	}
}
