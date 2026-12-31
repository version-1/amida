package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

func TestChildVersions(t *testing.T) {
	files := map[string]string{
		"workflows/main.yaml": `name: test
root:
  input: {}
  output: {}
  publish: {}
  start: start
  nodes:
    - id: start
      input: {topic: {literal: hello}}
      action:
        type: graph
        inline:
          input: {required: [topic]}
          output: {required: [answer]}
          publish: {answer: '${nodes.fixed.output.answer}'}
          start: fixed
          nodes:
            - id: fixed
              input: {topic: '${input.topic}'}
              action: {type: graph, shared: {path: graphs/g.yaml, version: v1}}
    - id: latest
      input: {topic: '${nodes.start[latest].output.answer}'}
      action: {type: graph, shared: {path: graphs/g.yaml, version: latest}}
  edges:
    - {from: start, to: latest}
    - from: latest
      to: start
      condition: {ref: '${nodes.latest[latest].output.answer}', op: eq, value: again}`,
		"graphs/v1/g.yaml": `input: {}
output: {}
publish: {answer: '${nodes.old.output}'}
start: old
nodes: [{id: old, action: {type: command, command: echo}}]`,
		"graphs/g.yaml": `input: {}
output: {}
publish: {answer: '${nodes.new.output}'}
start: new
nodes: [{id: new, action: {type: command, command: echo}}]`,
	}
	snap, err := workflow.Freeze("workflows/main.yaml", func(path string) (string, error) { return files[path], nil })
	checkScheduler(t, err)
	clear(files)
	plan, err := CompileSnapshot(*snap)
	checkScheduler(t, err)
	s := newScheduler(t, plan, 1)
	var seen []string
	s.Execute = func(ctx context.Context, d Dispatch) Response {
		id := d.Work.Run.NodeID
		seen = append(seen, id)
		if d.Workspace != s.Root || len(d.State.Successes) != 0 || d.State.Input.(map[string]any)["topic"] != "hello" {
			t.Error(d)
		}
		value := "hello"
		if id == "new" {
			value = "again"
			if len(seen) >= 4 {
				value = "stop"
			}
		}
		return Response{Result: Result{Output: value}}
	}
	checkScheduler(t, s.Run(t.Context(), nil))
	g := savedGraph(t, &s)
	if !reflect.DeepEqual(seen, []string{"old", "new", "old", "new"}) || g.Outcome() != Succeeded || len(g.State.Successes) != 4 {
		t.Fatal(seen, g)
	}
}

func nested(child Graph) Graph {
	return Graph{Start: "start", Nodes: map[string]Node{"start": {Child: &child}}}
}

func TestChildRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		leaf := Graph{Start: "ask", Nodes: map[string]Node{"ask": {}}, Publish: workflow.Bindings{"answer": "${nodes.ask.output}"}}
		g := nested(leaf)
		n := g.Nodes["start"]
		n.Timeout = time.Second
		n.Isolated = true
		g.Nodes["start"] = n
		s, reopen := persistentScheduler(t, g)
		root, err := workspace.Create(t.TempDir(), "i", "r")
		checkScheduler(t, err)
		s.Root = root.Path()
		var isolated string
		s.Isolate = func(_ context.Context, path string) (string, error) {
			if path != s.Root || isolated != "" {
				t.Fatal("duplicate or invalid copy")
			}
			w, err := root.Child(true)
			isolated = w.Path()
			return isolated, err
		}
		s.Execute = func(_ context.Context, d Dispatch) Response {
			if d.Workspace != isolated || isolated == s.Root {
				t.Error("wrong workspace")
			}
			if d.Resume == nil {
				if err := os.WriteFile(filepath.Join(d.Workspace, "answer"), []byte("ok"), 0600); err != nil {
					t.Error(err)
				}
				return Response{Wait: &store.WaitState{Kind: "human"}}
			}
			data, err := os.ReadFile(filepath.Join(d.Workspace, "answer"))
			if err != nil {
				t.Error(err)
			}
			return Response{Result: Result{Output: string(data)}}
		}
		runUntilIdle(t, s)
		snap := snapshot(t, *s)
		if snap.State.Status != "waiting" || len(snap.State.Waits) != 1 {
			t.Fatal(snap)
		}
		if _, err := os.Stat(filepath.Join(s.Root, "answer")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		reopen()
		changes := make(chan Notification, 3)
		changes <- Notification{RunID: "run/1", AttemptID: snap.Attempts["run/1"][0].ID}
		for id := range snap.State.Waits {
			note := Notification{RunID: id, AttemptID: snap.Attempts[id][0].ID, Resume: true}
			changes <- note
			changes <- note
		}
		checkScheduler(t, s.Run(t.Context(), changes))
		reopen()
		checkScheduler(t, s.Run(t.Context(), nil))
		state := savedGraph(t, s).State
		if len(state.Successes) != 1 || !reflect.DeepEqual(state.Successes[0].Output, map[string]any{"answer": "ok"}) || len(snapshot(t, *s).Attempts["run/1"]) != 1 {
			t.Fatal(state)
		}
	})
}

func TestChildFailures(t *testing.T) {
	for _, tc := range []struct {
		name          string
		publish       workflow.Bindings
		failure, want ErrorClass
	}{
		{"execution", nil, Execution, Execution},
		{"parent reference", workflow.Bindings{"x": "${nodes.start.output}"}, "", Validation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScheduler(t, nested(Graph{Start: "inner", Nodes: map[string]Node{"inner": {}}, Publish: tc.publish}), 1)
			s.Execute = func(context.Context, Dispatch) Response { return Response{Result: Result{Error: tc.failure}} }
			checkScheduler(t, s.Run(t.Context(), nil))
			g := savedGraph(t, &s)
			if g.Outcome() != Failed || g.State.Run.Attempts[0].Error != tc.want {
				t.Fatal(g)
			}
		})
	}
}

func TestChildDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := nested(nested(Graph{Start: "leaf", Nodes: map[string]Node{"leaf": {}}}))
		n := g.Nodes["start"]
		n.ActionTimeout = time.Second
		g.Nodes["start"] = n
		s, _ := persistentScheduler(t, g)
		start := time.Now()
		s.Execute = func(ctx context.Context, d Dispatch) Response {
			if end, ok := ctx.Deadline(); !ok || end.Sub(start) != time.Second {
				t.Error(end)
			}
			<-ctx.Done()
			return Response{}
		}
		checkScheduler(t, s.Run(t.Context(), nil))
		run := savedGraph(t, s)
		if run.Outcome() != Failed || run.State.Run.Attempts[0].Error != Timeout {
			t.Fatal(run)
		}
	})
}

func TestChildCompilation(t *testing.T) {
	const call = `{"type":"graph","shared":{"path":"graphs/x.json","version":"latest"}}`
	snap := workflow.Snapshot{
		Workflow: json.RawMessage(`{"root":{"input":{},"output":{},"start":"a","nodes":[{"id":"a","action":` + call + `},{"id":"b","action":` + call + `}]}}`),
		Shared:   map[string]json.RawMessage{"graphs/x.json": json.RawMessage(`{"input":{},"output":{},"start":"leaf","nodes":[{"id":"leaf","action":{"type":"command","command":"echo"}}]}`)},
	}
	g, err := CompileSnapshot(snap)
	checkScheduler(t, err)
	if g.Nodes["a"].Child == nil || g.Nodes["a"].Child != g.Nodes["b"].Child {
		t.Fatal("shared plan compiled twice")
	}
	snap.Workflow = json.RawMessage(`{"timeout_ms":9223372036855,"root":{"input":{},"output":{},"start":"a"}}`)
	if _, err := CompileSnapshot(snap); err == nil {
		t.Fatal("overflow accepted")
	}
}

type interruptReturn struct {
	RunStore
	err error
}

func (db interruptReturn) UpdateRun(ctx context.Context, key store.RunKey, u store.RunUpdate) error {
	if a := u.Attempt; a != nil && a.NodeRunID == "run/1" && a.Status == "succeeded" {
		return db.err
	}
	return db.RunStore.UpdateRun(ctx, key, u)
}

func TestChildReturnAfterCrash(t *testing.T) {
	s, reopen := persistentScheduler(t, nested(Graph{Start: "private", Nodes: map[string]Node{"private": {}}}))
	crash := errors.New("interrupted before caller commit")
	s.Store = interruptReturn{s.Store, crash}
	calls := 0
	s.Execute = func(context.Context, Dispatch) Response { calls++; return Response{Result: Result{Output: "private"}} }
	if err := s.Run(t.Context(), nil); !errors.Is(err, crash) {
		t.Fatal(err)
	}
	reopen()
	checkScheduler(t, s.Run(t.Context(), nil))
	state := savedGraph(t, s).State
	if calls != 1 || len(state.Successes) != 1 {
		t.Fatal(calls, state)
	}
	v, err := workflow.NewValues(state.GraphRunID, state.Input, nil, state.Successes)
	checkScheduler(t, err)
	if _, err = v.Resolve("${nodes.private.output}"); !errors.Is(err, workflow.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestChildParentCancellation(t *testing.T) {
	s := newScheduler(t, nested(nested(Graph{Start: "leaf", Nodes: map[string]Node{"leaf": {}}})), 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := make(chan struct{})
	s.Execute = func(child context.Context, d Dispatch) Response {
		cancel()
		<-child.Done()
		close(stopped)
		return Response{}
	}
	if err := s.Run(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("descendant not cancelled")
	}
	if len(savedGraph(t, &s).State.Successes) != 0 {
		t.Fatal("cancelled child published output")
	}
}
