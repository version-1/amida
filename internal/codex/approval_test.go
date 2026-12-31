package codex

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestApprovalLifetime(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	instance := uuid.New()
	b := NewApprovals(db, new(project.Mask), time.Minute)
	await := func(g uint64, status string) store.Approval {
		t.Helper()
		for ctx.Err() == nil {
			rows, err := db.Approvals(ctx, instance)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range rows {
				if a.Generation == g && a.Status == status {
					return a
				}
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("missing %d %s", g, status)
		return store.Approval{}
	}
	for i, status := range []string{"resolved", "disconnected", "expired", "cancelled"} {
		g := uint64(i + 1)
		if status == "expired" {
			b.timeout = 100 * time.Millisecond
		} else {
			b.timeout = time.Minute
		}
		key := turnKey{g, Scope{"th", "tu"}}
		b.bind(key, approvalOrigin{ctx: ctx, Approval: store.Approval{InstanceID: instance, RunID: "run", NodeID: "node", AttemptID: "attempt"}})
		tr, p := connect(t, g, b.handle)
		p.send(`{"id":"1","method":%q,"params":{"itemId":"it","threadId":"th","turnId":"tu"}}`, approval)
		a := await(g, "waiting_approval")
		if a.Decision != "" {
			t.Fatal("replayed decision")
		}
		switch status {
		case "resolved":
			if ok, err := b.Answer(ctx, instance, a.ID, "decline"); err != nil || !ok {
				t.Fatal(ok, err)
			}
			if got := p.read(); string(got.Result) != `{"decision":"decline"}` {
				t.Fatal(got)
			}
			await(g, "recorded")
			b.resolve(g, []byte(`{"threadId":"th","requestId":"1"}`))
		case "disconnected":
			tr.Close()
		case "cancelled":
			b.finish(key, "cancelled")
		}
		await(g, status)
		if ok, err := b.Answer(ctx, instance, a.ID, "accept"); err != nil || ok {
			t.Fatal(status, ok, err)
		}
		tr.Close()
	}
	db2, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.Close() }()
	rows, err := db2.Approvals(ctx, instance)
	if err != nil || len(rows) != 4 || rows[0].Decision != "decline" {
		t.Fatal(rows, err)
	}
}

func TestApprovalChoices(t *testing.T) {
	for _, invalid := range []string{"null", "[]", `["unknown"]`, `[{"unrecognized":true}]`} {
		if len(choices(commandApproval, approvalParams{AvailableDecisions: json.RawMessage(invalid)})) != 0 {
			t.Fatal(invalid)
		}
	}
}

func TestResolvedBeforeTurnBinding(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	b := NewApprovals(db, new(project.Mask), time.Minute)
	done := make(chan struct{})
	_, p := connect(t, 1, func(ctx context.Context, r Request) (any, *RPCError) {
		defer close(done)
		return b.handle(ctx, r)
	})
	p.send(`{"id":19,"method":%q,"params":{"threadId":"th","turnId":"tu","itemId":"it"}}`, approval)
	p.send(`{"method":"serverRequest/resolved","params":{"threadId":"th","requestId":19}}`)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stale handler still waiting")
	}
}
