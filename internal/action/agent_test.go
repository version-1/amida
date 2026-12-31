package action

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

// Run the test executable as the supervisor's stdio child. Every unexpected
// field (including approval/network/sandbox overrides) fails the request.
func TestAgentServer(t *testing.T) {
	if os.Getenv("AMIDA_AGENT_CHILD") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	threads, turns := 0, 0
	for scanner.Scan() {
		var r struct {
			ID     int
			Result map[string]string
			Method string
			Params map[string]any
		}
		if json.Unmarshal(scanner.Bytes(), &r) != nil {
			os.Exit(2)
		}
		p := r.Params
		var result any
		switch r.Method {
		case "":
			if r.ID != 77 || r.Result["decision"] != "accept" {
				os.Exit(11)
			}
			fmt.Println(`{"method":"serverRequest/resolved","params":{"requestId":77,"threadId":"th1"}}`)
			continue
		case "initialize":
			result = map[string]string{"userAgent": "fake"}
		case "initialized":
			continue
		case "account/read":
			result = map[string]bool{"requiresOpenaiAuth": false}
		case "model/list":
			result = json.RawMessage(`{"data":[{"model":"base","supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"high"}]},{"model":"other","supportedReasoningEfforts":[{"reasoningEffort":"high"}]}]}`)
		case "thread/start":
			if len(p) != 1 || p["cwd"] == nil {
				os.Exit(3)
			}
			threads++
			result = map[string]any{"thread": map[string]string{"id": fmt.Sprint("th", threads)}, "model": "base", "reasoningEffort": "low"}
			if p["cwd"] == "/unknown" {
				result = map[string]any{"thread": map[string]string{"id": "unknown"}}
			}
		case "thread/resume":
			if len(p) != 2 || p["cwd"] == nil {
				os.Exit(4)
			}
			result = map[string]any{"thread": map[string]any{"id": p["threadId"]}, "model": "other", "reasoningEffort": "high"}
		case "turn/start":
			turns++
			if p["cwd"] == "/lost" {
				result = map[string]any{}
				break
			}
			expected := 5
			if os.Getenv("AMIDA_STRUCTURED") == "1" {
				expected++
				schema, _ := p["outputSchema"].(map[string]any)
				if schema["type"] != "object" {
					os.Exit(8)
				}
				items := p["input"].([]any)
				text := items[0].(map[string]any)["text"].(string)
				if err := os.WriteFile(filepath.Join(p["cwd"].(string), "received"), []byte(text), 0600); err != nil {
					os.Exit(9)
				}
			}
			if turns == 1 && p["cwd"] == "/override" {
				expected++
				if p["outputSchema"] == nil {
					os.Exit(5)
				}
			}
			if len(p) != expected || p["input"] == nil {
				os.Exit(6)
			}
			id := fmt.Sprintf("%s/%s/%s/%s/%d", p["threadId"], p["model"], p["effort"], p["cwd"], turns)
			if p["cwd"] == "/approval" {
				fmt.Printf(`{"id":77,"method":"item/commandExecution/requestApproval","params":{"threadId":"th1","turnId":%q,"itemId":"item","command":"echo private-value","availableDecisions":["accept","decline"]}}`+"\n", id)
			}
			result = map[string]any{"turn": map[string]string{"id": id}}
		default:
			os.Exit(7)
		}
		if json.NewEncoder(os.Stdout).Encode(map[string]any{"id": r.ID, "result": result}) != nil {
			return
		}
	}
}

func agentServer(t *testing.T, approvals ...*codex.Approvals) *codex.Supervisor {
	t.Helper()
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\nexec \"$AMIDA_AGENT_EXE\" -test.run=^TestAgentServer$\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMIDA_AGENT_CHILD", "1")
	t.Setenv("AMIDA_AGENT_EXE", exe)
	t.Setenv("PATH", dir)
	s := codex.NewSupervisor()
	if len(approvals) > 0 {
		s.Approvals = approvals[0]
	}
	t.Cleanup(func() {
		if err := s.Stop(); err != nil {
			t.Error(err)
		}
	})
	s.Start(t.Context())
	for deadline := time.Now().Add(5 * time.Second); s.Status().State != "ready"; {
		if time.Now().After(deadline) {
			t.Fatal(s.Status())
		}
		time.Sleep(time.Millisecond)
	}
	return s
}

func agentDB(t *testing.T) (*store.Store, AgentAttempt) {
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	inst, err := (project.Service{Store: db}).Create(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Trust(t.Context(), inst.ID, true); err != nil {
		t.Fatal(err)
	}
	return db, AgentAttempt{InstanceID: inst.ID, NodeRunID: "node", GraphRunID: "graph", Turn: codex.TurnRequest{Cwd: "/work", Input: []json.RawMessage{json.RawMessage(`{"type":"text","text":"test"}`)}}}
}

func TestAgentMissingTurnID(t *testing.T) {
	db, a := agentDB(t)
	s := agentServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	a.Turn.AttemptID = "lost"
	a.Turn.Cwd = "/lost"
	saved := 0
	checkpoint := func() error { saved++; return nil }
	if _, err := a.Start(ctx, s, db, checkpoint); err == nil || saved != 1 {
		t.Fatal(err, saved)
	}
	a.Turn.AttemptID = "retry"
	a.Turn.Cwd = "/work"
	if _, err := a.Start(ctx, s, db, checkpoint); err == nil {
		t.Fatal("unresolved turn was replayed")
	}
	record, err := db.CodexAttempt(ctx, "lost")
	if err != nil || record.Active != 1 || record.TurnID != "" {
		t.Fatal(record, err)
	}
}

func TestAgentRechecksIdentity(t *testing.T) {
	db, a := agentDB(t)
	s := agentServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	a.Turn.AttemptID = "first"
	checkpoint := func() error { return nil }
	first, err := a.Start(ctx, s, db, checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	a.Turn.AttemptID = "queued"
	result := make(chan error, 1)
	go func() { _, err := a.Start(ctx, s, db, checkpoint); result <- err }()
	select {
	case err := <-result:
		t.Fatalf("unexpected early result: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	if _, err = db.Trust(ctx, a.InstanceID, false); err != nil {
		t.Fatal(err)
	}
	if err = first.Complete(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-result; !errors.Is(err, project.ErrUntrusted) {
		t.Fatal(err)
	}
	p, err := db.Trust(ctx, a.InstanceID, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(p.Path, ".amida/project.yaml"), filepath.Join(p.Path, "old.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Start(ctx, s, db, checkpoint); !errors.Is(err, project.ErrChanged) {
		t.Fatal(err)
	}
}

func TestAgentSessions(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	db, a := agentDB(t)
	server := agentServer(t)
	checkpoint := func() error { return errors.New("unexpected disconnect") }
	start := func(id, want string) *codex.ActiveTurn {
		t.Helper()
		a.Turn.AttemptID = id
		turn, err := a.Start(ctx, server, db, checkpoint)
		if err != nil {
			t.Fatal(err)
		}
		if turn.TurnID != want {
			t.Fatalf("got %s want %s", turn.TurnID, want)
		}
		saved, err := db.CodexAttempt(ctx, id)
		if err != nil || saved.TurnID != want || saved.ThreadID != turn.ThreadID || saved.Generation != int64(turn.Generation) || saved.Cwd != a.Turn.Cwd || saved.Active != 1 {
			t.Fatal(saved, err)
		}
		return turn
	}
	finish := func(turn *codex.ActiveTurn) {
		t.Helper()
		if err := turn.Complete(ctx); err != nil {
			t.Fatal(err)
		}
	}
	defaults := func(model, effort string) {
		t.Helper()
		if _, err := db.Defaults(ctx, a.InstanceID, model, effort); err != nil {
			t.Fatal(err)
		}
	}
	defaults("base", "high")
	a.Turn.Action.Model = "other"
	a.Turn.Cwd = "/override"
	a.Turn.OutputSchema = json.RawMessage(`{"type":"object"}`)
	parent := start("first", "th1/other/high//override/1")
	saved, err := db.CodexAttempt(ctx, "first")
	if err != nil || saved.Model != "other" || saved.Effort != "high" {
		t.Fatal(saved, err)
	}
	short, stop := context.WithTimeout(ctx, 30*time.Millisecond)
	defer stop()
	a.Turn.AttemptID = "waiting"
	if _, err := a.Start(short, server, db, checkpoint); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	finish(parent)
	defaults("other", "low")
	a.Turn.Action = codex.Settings{Effort: "high"}
	a.Turn.OutputSchema = nil
	finish(start("retry", "th1/other/high//override/2"))
	defaults("", "")
	a.Turn.Action = codex.Settings{}
	a.Turn.Cwd = "/work"
	a.NodeRunID = "recovery"
	finish(start("new-node", "th2/base/low//work/3"))
	a.Session = "shared"
	finish(start("parent", "th3/base/low//work/4"))
	a.BranchPath = []string{"left"}
	left := start("left", "th4/base/low//work/5")
	a.BranchPath = []string{"right"}
	right := start("right", "th5/base/low//work/6")
	finish(left)
	finish(right)
	a.BranchPath = nil
	a.NodeRunID = "joined"
	finish(start("join", "th3/base/low//work/7"))
	a.GraphRunID = "next"
	finish(start("another-graph", "th6/base/low//work/8"))
	if err := server.Stop(); err != nil {
		t.Fatal(err)
	}
	server = agentServer(t)
	a.Session = ""
	a.NodeRunID = "node"
	finish(start("resume", "th1/base/low//work/1"))
}

func TestAgentRejectsInvalidSettings(t *testing.T) {
	db, a := agentDB(t)
	s := agentServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, tc := range []struct{ cwd, model, effort string }{
		{"/unknown", "", "high"}, {"/unknown", "base", ""}, {"/work", "other", "low"}, {"/work", "absent", "high"},
	} {
		a.NodeRunID = tc.cwd
		a.Turn.Cwd = tc.cwd
		a.Turn.AttemptID = "rejected"
		a.Turn.Action = codex.Settings{Model: tc.model, Effort: tc.effort}
		if _, err := a.Start(ctx, s, db, func() error { return nil }); !errors.Is(err, codex.ErrConfiguration) {
			t.Fatal(tc, err)
		}
	}
	a.Turn.Action = codex.Settings{}
	a.Turn.AttemptID = "accepted"
	turn, err := a.Start(ctx, s, db, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if turn.TurnID != "th2/base/low//work/1" {
		t.Fatal(turn.TurnID)
	}
	if err := turn.Complete(ctx); err != nil {
		t.Fatal(err)
	}
}

func ApprovalFixture(t *testing.T) (*store.Store, AgentAttempt, *codex.Supervisor) {
	t.Helper()
	db, a := agentDB(t)
	mask := new(project.Mask)
	mask.Add("private-value")
	return db, a, agentServer(t, codex.NewApprovals(db, mask, time.Minute))
}
