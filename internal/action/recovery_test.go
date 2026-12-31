package action

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

func TestRetryPreservesResolvedInput(t *testing.T) {
	t.Setenv("AMIDA_STRUCTURED", "1")
	server := agentServer(t)
	db, a := agentDB(t)
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	key := store.RunKey{InstanceID: a.InstanceID, RunID: uuid.New()}
	check(db.CreateRun(ctx, key, json.RawMessage("{}"), store.RunState{Status: "running"}, store.Event{Kind: "start"}))
	w, err := workspace.Create(t.TempDir(), a.InstanceID.String(), key.RunID.String())
	check(err)
	plan, err := CompileAgent([]byte(`{"action":{"type":"agent","prompt":"original"},"input":{"x":{"secret":"KEY"}},"output":{"type":"object"}}`))
	check(err)
	v, err := workflow.NewValues("graph", nil, nil, nil)
	check(err)
	a.Turn.AttemptID = "original"
	calls := 0
	e := Executor{Lookup: func(string) (string, bool) { calls++; return "original-secret", true }}
	first, err := e.StartAgent(ctx, plan, AgentRun{Attempt: a, Workspace: w, RunID: key.RunID, Values: v}, server, db, func() error { return nil })
	check(err)
	path := filepath.Join(w.Path(), "received")
	input, err := os.ReadFile(path)
	check(err)
	check(os.WriteFile(path, nil, 0600))
	check(first.Complete(ctx))
	retry, err := first.Retry(ctx, server, db, "retry", func() error { return nil })
	check(err)
	received, err := os.ReadFile(path)
	check(err)
	if calls != 1 || !bytes.Equal(input, received) || first.ThreadID != retry.ThreadID || first.TurnID == retry.TurnID {
		t.Fatal("retry changed the session or input")
	}
	check(retry.Complete(ctx))
}
