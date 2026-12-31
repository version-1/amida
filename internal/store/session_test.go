package store

import (
	"errors"
	"testing"
)

func TestCodexAttemptRecovery(t *testing.T) {
	dir := t.TempDir()
	var run RunKey
	t.Run("reserve", func(t *testing.T) {
		s := openStore(t, dir)
		run = newRun(t, s)
		ctx := t.Context()
		state := RunState{Status: "running", Nodes: map[string]NodeState{"node": {Status: AttemptRunning}}}
		attempt := Attempt{ID: "first", NodeRunID: "node", Status: AttemptRunning}
		if err := s.UpdateRun(ctx, run, RunUpdate{1, state, &attempt, Event{Kind: "started"}}); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveSession(ctx, Session{InstanceID: run.InstanceID.String(), SessionKey: "scope", ThreadID: "thread", DefaultModel: "default", DefaultEffort: "low"}); err != nil {
			t.Fatal(err)
		}
		if err := s.ReserveTurn(ctx, TurnReservation{AttemptID: attempt.ID, ThreadID: "thread", Generation: 3, Model: "chosen", Effort: "high", Cwd: "/work"}); err != nil {
			t.Fatal(err)
		}
		if err := s.BindTurn(ctx, attempt.ID, "turn"); err != nil {
			t.Fatal(err)
		}
	})
	s := openStore(t, dir)
	ctx := t.Context()
	attempt := readRun(t, s, run).Attempts["node"][0]
	record, err := s.CodexAttempt(ctx, attempt.ID)
	if err != nil || record.TurnID != "turn" || record.Generation != 3 || record.ThreadID != "thread" || record.Model != "chosen" || record.Effort != "high" {
		t.Fatal(record, err)
	}
	if err = s.BindTurn(ctx, attempt.ID, "late"); !errors.Is(err, ErrStaleAttempt) {
		t.Fatal(err)
	}
	next := TurnReservation{AttemptID: "retry", ThreadID: "thread", Generation: 4, Model: "default", Effort: "low", Cwd: "/work"}
	if err = s.ReserveTurn(ctx, next); err == nil {
		t.Fatal("accepted before recovery")
	}
	if err = s.FinishTurn(ctx, attempt.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.ReserveTurn(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err = s.FinishTurn(ctx, attempt.ID); !errors.Is(err, ErrStaleAttempt) {
		t.Fatal(err)
	}
}
