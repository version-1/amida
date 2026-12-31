package codex

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/version-1/amida/internal/store"
)

func TestScopedInterrupt(t *testing.T) {
	tr, p := connect(t, 9, nil)
	turn := ActiveTurn{Scope: Scope{"thread", "turn"}, Transport: tr, Generation: 9}
	done := make(chan error, 1)
	go func() { done <- turn.Interrupt(p.ctx) }()
	m := p.read()
	var ids Scope
	if m.Method != "turn/interrupt" || json.Unmarshal(m.Params, &ids) != nil || ids != turn.Scope {
		t.Fatal(m)
	}
	p.send(`{"id":%s,"result":{}}`, m.ID)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := tr.Bind(Scope{"other", "turn"}, "b"); err != nil {
		t.Fatal(err)
	}
	p.send(`{"method":"turn/completed","params":{"threadId":"other","turn":{"id":"turn","status":"completed","items":[]}}}`)
	if err := tr.Bind(turn.Scope, "a"); err != nil {
		t.Fatal(err)
	}
	p.send(`{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"turn","status":"interrupted","items":[]}}}`)
	target, err := turn.NextEvent(p.ctx)
	if err != nil || target.AttemptID != "a" {
		t.Fatal(target, err)
	}
	e, err := tr.Next(p.ctx)
	if err != nil || e.AttemptID != "b" {
		t.Fatal(e, err)
	}
}

func TestStoppedWithoutFinalAnswer(t *testing.T) {
	tr, p := connect(t, 9, nil)
	done := make(chan error, 1)
	var obs TurnObservation
	go func() {
		var err error
		obs, err = tr.Reconcile(p.ctx, store.CodexAttempt{AttemptID: "a", ThreadID: "th", TurnID: "tu", Active: 1})
		done <- err
	}()
	m := p.read()
	p.send(`{"id":%s,"result":{"thread":{"id":"th","turns":[{"id":"tu","status":"completed","itemsView":"summary","items":[]}]}}}`, m.ID)
	m = p.read()
	if m.Method != "thread/turns/list" {
		t.Fatal(m)
	}
	p.send(`{"id":%s,"result":{"data":[]}}`, m.ID)
	if err := <-done; !errors.Is(err, ErrUnknownTurn) || !obs.Stopped || obs.Completion != nil {
		t.Fatal(obs, err)
	}
}

func TestReconcileHistory(t *testing.T) {
	for _, status := range []string{"completed", "failed", "interrupted", "inProgress", "unknown", "missing", "cycle"} {
		t.Run(status, func(t *testing.T) {
			tr, p := connect(t, 9, nil)
			a := store.CodexAttempt{AttemptID: "a", ThreadID: "thread", TurnID: "turn", Active: 1, Cwd: "/work"}
			var obs TurnObservation
			done := make(chan error, 1)
			go func() { var err error; obs, err = tr.Reconcile(p.ctx, a); done <- err }()
			m := p.read()
			if m.Method != "thread/resume" {
				t.Fatal(m)
			}
			p.send(`{"id":%s,"result":{"thread":{"id":"thread","turns":[{"id":"other","status":"completed"}]},"turnsBackwardsCursor":"first"}}`, m.ID)
			for _, cursor := range []string{"first", "second"} {
				m = p.read()
				var req struct{ ThreadID, Cursor, ItemsView, SortDirection string }
				if m.Method != "thread/turns/list" || json.Unmarshal(m.Params, &req) != nil || req.ThreadID != "thread" || req.Cursor != cursor || req.ItemsView != "full" || req.SortDirection != "desc" {
					t.Fatal(m)
				}
				if cursor == "first" || status == "cycle" {
					p.send(`{"id":%s,"result":{"data":[],"nextCursor":"second"}}`, m.ID)
				} else if status == "missing" {
					p.send(`{"id":%s,"result":{"data":[]}}`, m.ID)
				} else {
					p.send(`{"id":%s,"result":{"data":[{"id":"turn","status":%q,"itemsView":"full","items":[{"type":"agentMessage","text":"{}"}]}]}}`, m.ID, status)
				}
			}
			err := <-done
			switch status {
			case "missing", "unknown", "cycle":
				if !errors.Is(err, ErrUnknownTurn) || obs.Stopped || obs.Running || obs.Completion != nil {
					t.Fatal(obs, err)
				}
			case "inProgress":
				if err != nil || !obs.Running || obs.Stopped {
					t.Fatal(obs, err)
				}
				p.send(`{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"turn","status":"completed","items":[]}}}`)
				e, err := tr.Next(p.ctx)
				if err != nil || e.AttemptID != "a" {
					t.Fatal(e, err)
				}
			default:
				if err != nil || !obs.Stopped || obs.Completion == nil {
					t.Fatal(obs, err)
				}
				r := TurnResult{Scope: Scope{"thread", "turn"}, Generation: 9, AttemptID: "a"}
				out, ok := r.Accept(*obs.Completion)
				if !ok || out.Status != status || status == "completed" && out.Text != "{}" {
					t.Fatal(out)
				}
				if _, ok := r.Accept(*obs.Completion); ok {
					t.Fatal("duplicate completion")
				}
			}
		})
	}
}
