package action

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/artifact"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

func TestAgentContract(t *testing.T) {
	for _, node := range []string{
		`{"action":{"type":"agent","prompt":"p"},"output":{"$ref":"#/$defs/r","$defs":{"r":{"type":"string"}}}}`,
		`{"action":{"type":"agent","prompt":"p","prompt_file":"p.md"},"output":{}}`,
		`{"action":{"type":"agent"},"output":{}}`,
		`{"action":{"type":"agent","prompt":"p"}}`,
		`{"action":{"type":"agent","prompt":"p"},"output":{"type":"bad"}}`,
		`{"action":{"type":"agent","prompt":"p"},"output":{"$ref":"unresolved.json"}}`,
	} {
		if _, err := CompileAgent([]byte(node)); err == nil {
			t.Fatal(node)
		}
	}
}

func TestStructuredTurns(t *testing.T) {
	ctx := t.Context()
	db, a := agentDB(t)
	key := store.RunKey{InstanceID: a.InstanceID, RunID: uuid.New()}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	state := store.RunState{Status: "running", Nodes: map[string]store.NodeState{"node": {NodeID: "edit"}}}
	check(db.CreateRun(ctx, key, json.RawMessage(`{}`), state, store.Event{Kind: "start"}))
	w, err := workspace.Create(filepath.Join(db.DataDir(), "workspaces"), a.InstanceID.String(), key.RunID.String())
	check(err)
	for _, name := range []string{"source", "report", "one", "two", "undeclared"} {
		check(os.WriteFile(filepath.Join(w.Path(), name), []byte(name+" content"), 0600))
	}
	check(os.Symlink("undeclared", filepath.Join(w.Path(), "link")))
	files := artifact.New(db)
	src, err := files.Register(ctx, w, artifact.Output{RunKey: key, NodeRunID: "node", Path: "source", MediaType: "text/plain"})
	check(err)
	// A database failure on the second file must roll back the first.
	first := src
	first.ID = uuid.New()
	if err = db.RecordArtifacts(ctx, []store.Artifact{first, src}); err == nil {
		t.Fatal("accepted duplicate ID")
	}
	if list, err := files.List(ctx, a.InstanceID); err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	values, err := workflow.NewValues("graph", nil, nil, nil)
	check(err)
	node := fmt.Sprintf(`{"action":{"type":"agent","prompt":"keep ${input}"},"input":{"src":{"artifact_id":"%s"},"x":{"literal":42},"credential":{"secret":"KEY"}},
 "output":{"type":"object","required":["files"],"properties":{"files":{"type":"array","items":{"type":"string"}}}},
 "artifacts":[{"name":"report","path":"report"},{"name":"generated","from":"${output.files}"}]}`, src.ID)
	plan, err := CompileAgent([]byte(node))
	check(err)
	t.Setenv("AMIDA_STRUCTURED", "1")
	server := agentServer(t)
	count := 1
	for i, tc := range []struct {
		status, text string
		failure      Failure
		size         int
	}{
		{"completed", "not json", Validation, 0},
		{"completed", `{"files":[]} {}`, Validation, 0},
		{"completed", `{"files":1}`, Validation, 0},
		{"completed", `{"files":["../outside"]}`, Validation, 0},
		{"completed", `{"files":["/etc/passwd"]}`, Validation, 0},
		{"completed", `{"files":["one","missing"]}`, Validation, 0},
		{"completed", `{"files":["link"]}`, Validation, 0},
		{"failed", `{"files":[]}`, Execution, 0},
		{"interrupted", `{"files":[]}`, "", 0},
		{"completed", `{"files":[]}`, "", 0},
		{"completed", `{"files":["one","two"]}`, "", 2},
	} {
		a.Turn.AttemptID = fmt.Sprint("attempt", i)
		const secret = "private\"<&value"
		executor := Executor{Lookup: func(string) (string, bool) { return fmt.Sprint(secret, i), true }}
		turn, err := executor.StartAgent(ctx, plan, AgentRun{Attempt: a, Workspace: w, RunID: key.RunID, Values: values}, server, db, func() error { return nil })
		check(err)
		received, err := os.ReadFile(filepath.Join(w.Path(), "received"))
		check(err)
		prompt, body, ok := strings.Cut(string(received), "\n\nInput (JSON):\n")
		if !ok || prompt != "keep ${input}" || strings.Contains(body, src.ID.String()) {
			t.Fatal(string(received))
		}
		var in struct {
			Src string
			X   int
		}
		check(json.Unmarshal([]byte(body), &in))
		if !filepath.IsLocal(in.Src) || in.X != 42 {
			t.Fatal(in)
		}
		data, err := os.ReadFile(filepath.Join(w.Path(), in.Src))
		check(err)
		if string(data) != "source content" {
			t.Fatal(string(data))
		}
		event := codex.Event{Scope: turn.Scope, AttemptID: a.Turn.AttemptID, Generation: turn.Generation, Method: "item/completed"}
		event.Params = []byte(fmt.Sprintf(`{"threadId":%q,"turnId":%q,"item":{"type":"commandExecution","aggregatedOutput":%q}}`, turn.ThreadID, turn.TurnID, "tool "+secret+"0"))
		turn.Accept(ctx, event)
		if i == 0 {
			usage := event
			usage.Method = "thread/tokenUsage/updated"
			usage.Params = []byte(fmt.Sprintf(`{"threadId":%q,"turnId":%q,"tokenUsage":{"total":{"totalTokens":901},"last":{"inputTokens":7,"outputTokens":3,"cachedInputTokens":2,"reasoningOutputTokens":0}}}`, turn.ThreadID, turn.TurnID))
			turn.Accept(ctx, usage)
			turn.Accept(ctx, usage)
			usage.Generation++
			turn.Accept(ctx, usage)
		}
		event.Params = []byte(fmt.Sprintf(`{"threadId":%q,"turnId":%q,"item":{"type":"agentMessage","text":%q}}`, turn.ThreadID, turn.TurnID, tc.text))
		if _, done := turn.Accept(ctx, event); done {
			t.Fatal("early result")
		}
		event.Method = "turn/completed"
		event.Params = []byte(fmt.Sprintf(`{"threadId":%q,"turn":{"id":%q,"status":%q,"items":[]}}`, turn.ThreadID, turn.TurnID, tc.status))
		result, done := turn.Accept(ctx, event)
		if !done || result.Failure != tc.failure || result.Canceled != (tc.status == "interrupted") || result.AttemptID != a.Turn.AttemptID {
			t.Fatal(i, result)
		}
		if _, again := turn.Accept(ctx, event); again {
			t.Fatal("duplicate terminal result")
		}
		if tc.failure != "" || result.Canceled {
			if result.Output != nil || result.Artifacts != nil {
				t.Fatal(result)
			}
		} else {
			count += 1 + tc.size
			if len(result.Artifacts["generated"].([]any)) != tc.size || result.Artifacts["report"] == nil {
				t.Fatal(result)
			}
		}
		list, err := files.List(ctx, a.InstanceID)
		check(err)
		if len(list) != count {
			t.Fatalf("attempt %d: got %d files, want %d", i, len(list), count)
		}
		for _, f := range list {
			if f.ID == src.ID {
				continue
			}
			if f.Name == "undeclared" || len(f.Inputs) != 1 || f.Inputs[0] != src.ID {
				t.Fatal(f)
			}
			file, err := files.Open(ctx, a.InstanceID, f.ID)
			check(err)
			content, err := io.ReadAll(file)
			check(err)
			check(file.Close())
			if string(content) != f.Name+" content" {
				t.Fatal(f)
			}
		}
		check(turn.Complete(ctx))
		var log strings.Builder
		check(db.WriteAttemptLog(ctx, key, a.Turn.AttemptID, &log))
		if strings.Contains(log.String(), "private") || !strings.Contains(log.String(), "tool [REDACTED]") {
			t.Fatal(log.String())
		}
		for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
			if !json.Valid([]byte(line)) {
				t.Fatal(line)
			}
		}
		history, err := db.AttemptHistory(ctx, key)
		check(err)
		if len(history) != i+1 || history[i].Finished == nil || history[i].TurnID != turn.TurnID || history[i].Failure != string(tc.failure) {
			t.Fatal(history)
		}
		u := history[0].Usage
		if u.Input == nil || *u.Input != 7 || u.Output == nil || *u.Output != 3 || u.Cached == nil || *u.Cached != 2 || u.Reasoning == nil || *u.Reasoning != 0 {
			t.Fatal(u)
		}
		if i > 0 && history[i].Usage != (store.Usage{}) {
			t.Fatal("retry inherited usage")
		}
		snap, err := db.ReadRun(ctx, key)
		check(err)
		if snap.Position != 1 {
			t.Fatal("diagnostics changed event stream")
		}
	}
}

func TestFrozenAgent(t *testing.T) {
	files := map[string]string{
		"workflows/main.yaml": `name: main
root:
  input: {}
  output: {}
  publish: {}
  start: a
  nodes:
    - id: a
      action: {type: agent, prompt_file: task.md}
      output: {$ref: result.schema.json}`,
		"workflows/task.md":            "original",
		"workflows/result.schema.json": `{"type":"object","required":["ok"]}`,
	}
	fixed, err := workflow.Freeze("workflows/main.yaml", func(path string) (string, error) { return files[path], nil })
	if err != nil {
		t.Fatal(err)
	}
	files["workflows/task.md"] = "changed"
	files["workflows/result.schema.json"] = "{}"
	var doc struct {
		Root struct{ Nodes []json.RawMessage }
	}
	if err = json.Unmarshal(fixed.Workflow, &doc); err != nil {
		t.Fatal(err)
	}
	p, err := CompileAgent(doc.Root.Nodes[0])
	if err != nil {
		t.Fatal(err)
	}
	if p.prompt != "original" || p.validator.Validate(map[string]any{}) == nil || p.validator.Validate(map[string]any{"ok": true}) != nil {
		t.Fatal("frozen definition not preserved")
	}
}
