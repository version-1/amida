package daemon

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/api"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workspace"
)

type restartFixture struct {
	t       *testing.T
	dir     string
	service project.Service
	h       routes
	key     store.RunKey
}

func checked(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func openFixture(t *testing.T, dir string, key store.RunKey) *restartFixture {
	f := &restartFixture{t: t, dir: dir, key: key}
	f.open()
	t.Cleanup(f.close)
	return f
}

func (f *restartFixture) open() {
	ctx := f.t.Context()
	db, err := store.Open(ctx, f.dir)
	checked(f.t, err)
	f.service = project.Service{Store: db}
	if f.key.InstanceID == uuid.Nil {
		checked(f.t, os.Mkdir(filepath.Join(f.dir, "project"), 0700))
		p, err := f.service.Create(ctx, filepath.Join(f.dir, "project"))
		checked(f.t, err)
		_, err = f.service.Trust(ctx, p.ID, true)
		checked(f.t, err)
		f.key.InstanceID = p.ID
	}
	f.h = f.routes(f.key.InstanceID)
}

func (f *restartFixture) routes(instance uuid.UUID) routes {
	return handler(f.t.Context(), nil, fstest.MapFS{}, api.NewAccess("example.com", "token", instance), Config{Projects: f.service})
}

func (f *restartFixture) close() {
	if f.service.Store == nil {
		return
	}
	f.h.stop()
	checked(f.t, f.service.Store.Close())
	f.service.Store = nil
}

func (f *restartFixture) restart() { f.close(); f.open() }

func (f *restartFixture) url() string { return "runs/" + f.key.RunID.String() }

func (f *restartFixture) start(def string) {
	_, err := f.service.SaveFile(f.t.Context(), f.key.InstanceID, "workflows/run.yaml", def, "")
	checked(f.t, err)
	request := runRequester(f.t)
	var list []api.Workflow
	request(f.h, "GET", "workflows", "", 200, &list)
	var run api.Run
	request(f.h, "POST", "workflows/"+list[0].WorkflowId+"/runs", fmt.Sprintf(`{"version":%d}`, list[0].Version), 201, &run)
	f.key.RunID = uuid.MustParse(run.RunId)
}

func (f *restartFixture) read() store.Snapshot {
	snap, err := f.service.Store.ReadRun(f.t.Context(), f.key)
	checked(f.t, err)
	return snap
}

func (f *restartFixture) at(position int64) store.Snapshot {
	f.t.Helper()
	for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
		snap := f.read()
		if snap.Position >= position {
			return snap
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.t.Fatalf("position %d not reached: %+v", position, f.read())
	return store.Snapshot{}
}

func (f *restartFixture) events(want string) {
	f.t.Helper()
	rows, err := f.service.Store.EventsAfter(f.t.Context(), f.key, 0, 50)
	checked(f.t, err)
	var kinds []string
	for i, row := range rows {
		if row.Position != int64(i+1) {
			f.t.Fatal(rows)
		}
		kinds = append(kinds, row.Kind)
	}
	if strings.Join(kinds, " ") != want {
		f.t.Fatalf("events %v, want %s", kinds, want)
	}
}

const retryWorkflow = `name: retry
root:
  input: {}
  output: {}
  publish: {}
  start: write
  nodes:
    - id: write
      timeout_ms: 10000
      retry: {max_attempts: 2, interval_ms: 1200, errors: [execution]}
      action: {type: command, command: /bin/sh, args: ["-c", "echo call >> calls; test -f tried || { touch tried; exit 1; }; echo true"]}
`

func (f *restartFixture) retryAt() time.Time {
	snap := f.at(3)
	var g engine.GraphRun
	checked(f.t, json.Unmarshal(snap.State.Data, &g))
	if len(g.Pending) != 1 || g.Pending[0].Run.Status != engine.Retrying {
		f.t.Fatal(snap.State.Status, g)
	}
	return g.Pending[0].Run.RetryAt
}

func TestDaemonRetryRestart(t *testing.T) {
	// Exit a second process with the WAL still open, bypassing all stop hooks.
	if dir := os.Getenv("AMIDA_TEST_CRASH_DIR"); dir != "" {
		f := openFixture(t, dir, store.RunKey{})
		f.start(retryWorkflow)
		f.retryAt()
		data, err := json.Marshal(f.key)
		checked(t, err)
		checked(t, os.WriteFile(filepath.Join(dir, "key"), data, 0600))
		os.Exit(23)
	}
	for _, mode := range []string{"graceful", "crash"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			var f *restartFixture
			if mode == "crash" {
				cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestDaemonRetryRestart$")
				cmd.Env = append(os.Environ(), "AMIDA_TEST_CRASH_DIR="+dir)
				out, err := cmd.CombinedOutput()
				if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 23 {
					t.Fatalf("%v: %s", err, out)
				}
				data, err := os.ReadFile(filepath.Join(dir, "key"))
				checked(t, err)
				var key store.RunKey
				checked(t, json.Unmarshal(data, &key))
				f = openFixture(t, dir, key)
			} else {
				f = openFixture(t, dir, store.RunKey{})
				f.start(retryWorkflow)
			}
			at := f.retryAt()
			f.restart()
			if got := f.retryAt(); !got.Equal(at) {
				t.Fatal(got, at)
			}
			f.restart()
			runWaiter(t, f.h)(f.url(), "succeeded")
			snap := f.read()
			id := f.key.RunID.String() + "/1"
			attempts := snap.Attempts[id]
			if len(attempts) != 2 || attempts[0].Status != "retrying" || attempts[1].Status != "succeeded" {
				t.Fatal(attempts)
			}
			var result engine.Result
			checked(t, json.Unmarshal(attempts[1].Result, &result))
			if result.At.Before(at) || *snap.State.Nodes[id].Remaining > 9*time.Second {
				t.Fatal(at, result.At, snap.State.Nodes[id])
			}
			f.restart()
			f.events("started attempt_started attempt_finished attempt_started attempt_finished")
		})
	}
}

func TestDaemonRetryExpiryAndCancellation(t *testing.T) {
	for _, mode := range []string{"expired", "cancelled", "foreign"} {
		t.Run(mode, func(t *testing.T) {
			f := openFixture(t, t.TempDir(), store.RunKey{})
			f.start(retryWorkflow)
			f.retryAt()
			if mode == "cancelled" {
				runRequester(t)(f.h, "POST", f.url()+"/cancel", "", 202, nil)
			}
			f.h.stop()
			snap := f.read()
			if mode == "cancelled" {
				f.restart()
				if got := f.read(); got.State.Status != "cancelled" || got.Position != snap.Position {
					t.Fatal(got)
				}
				return
			}
			// Simulate downtime longer than both the retry interval and node budget.
			snap.State.MeasuredAt = snap.State.MeasuredAt.Add(-time.Minute)
			checked(t, f.service.Store.UpdateRun(t.Context(), f.key, store.RunUpdate{ExpectedPosition: snap.Position, State: snap.State, Event: store.Event{Kind: "elapsed"}}))
			if mode == "foreign" {
				other, err := f.service.Create(t.Context(), t.TempDir())
				checked(t, err)
				h := f.routes(other.ID)
				defer h.stop()
				ids, err := f.service.Store.UnfinishedRunIDs(t.Context(), other.ID)
				checked(t, err)
				if len(ids) != 0 || f.read().Position != 4 {
					t.Fatal(ids)
				}
				return
			}
			f.restart()
			runWaiter(t, f.h)(f.url(), "failed")
			f.events("started attempt_started attempt_finished elapsed deadline_expired")
			if len(f.read().Attempts[f.key.RunID.String()+"/1"]) != 1 {
				t.Fatal("retried after expiry")
			}
		})
	}
}

func TestDaemonHoldsInterruptedHTTP(t *testing.T) {
	endpoint, arrived, _, _ := runEndpoint()
	defer endpoint.Close()
	f := openFixture(t, t.TempDir(), store.RunKey{})
	f.start(fmt.Sprintf(`name: uncertain
root:
  input: {}
  output: {}
  publish: {}
  start: send
  nodes:
    - id: send
      retry: {max_attempts: 3, errors: [execution, timeout]}
      action: {type: http, method: POST, url: "%s"}
`, endpoint.URL))
	select {
	case <-arrived:
	case <-time.After(3 * time.Second):
		t.Fatal("no request")
	}
	f.restart()
	snap := f.at(3)
	id := f.key.RunID.String() + "/1"
	attempt := snap.Attempts[id][0].ID
	r, err := engine.PendingRecovery(snap, id, attempt)
	checked(t, err)
	if !r.InputUnavailable || r.Stopped {
		t.Fatal(r)
	}
	f.restart()
	if _, err := engine.DecideRecovery(t.Context(), f.service.Store, f.key, id, attempt, "retry"); err == nil {
		t.Fatal("allowed resend")
	}
	_, err = engine.DecideRecovery(t.Context(), f.service.Store, f.key, id, attempt, "fail")
	checked(t, err)
	runWaiter(t, f.h)(f.url(), "failed")
	f.events("started attempt_started attempt_waiting recovery_decided recovery_applied")
	if len(arrived) != 0 {
		t.Fatal("HTTP request repeated")
	}
}

func TestDaemonRestoresSharedChildAndParallelBranch(t *testing.T) {
	f := openFixture(t, t.TempDir(), store.RunKey{})
	const child = `input: {}
output: {}
publish: {ok: '${nodes.check.output}'}
start: mark
nodes:
  - id: mark
    action: {type: command, command: /bin/sh, args: ["-c", "test ! -f marker && echo saved > marker && echo true"]}
  - id: ask
    action: {type: human, prompt: "Continue?", wait_timeout_ms: 60000}
  - id: check
    action: {type: command, command: /bin/sh, args: ["-c", "grep -qx saved marker && echo true"]}
    artifacts: [{name: marker, path: marker}]
edges: [{from: mark, to: ask}, {from: ask, to: check}]
`
	const path = "graphs/review.yaml"
	file, err := f.service.SaveFile(t.Context(), f.key.InstanceID, path, child, "")
	checked(t, err)
	f.start(`name: branches
max_parallel: 2
root:
  input: {}
  output: {}
  publish: {ok: '${nodes.call.output.ok}'}
  start: split
  nodes:
    - id: split
      action: {type: command, command: /bin/echo, args: ["true"]}
    - id: call
      action: {type: graph, workspace: isolated, shared: {path: graphs/review.yaml, version: latest}}
    - id: sibling
      action: {type: command, command: /bin/sh, args: ["-c", "echo done >> calls; echo true"]}
    - id: after
      action: {type: command, command: /bin/sh, args: ["-c", "test ! -f marker && echo done > result && echo true"]}
      artifacts: [{name: result, path: result}]
  edges: [{from: split, to: call}, {from: split, to: sibling}, {from: call, to: after}]
`)
	runWaiter(t, f.h)(f.url(), "waiting")
	before := f.read()
	if len(before.State.Branches) != 2 || len(before.State.Waits) != 1 {
		t.Fatal(before.State)
	}
	var requests []api.HumanRequest
	request := runRequester(t)
	request(f.h, "GET", f.url()+"/approvals", "", 200, &requests)
	if len(requests) != 1 {
		t.Fatal(requests)
	}
	_, err = f.service.SaveFile(t.Context(), f.key.InstanceID, path, strings.Replace(child, "grep -qx saved", "grep -qx changed", 1), file.Version)
	checked(t, err)
	f.restart()
	f.restart()
	if got := f.read().Position; got != before.Position {
		t.Fatal(got, before.Position)
	}
	request(f.h, "POST", f.url()+"/approvals/"+requests[0].RequestId.String(), `{"approved":true}`, 204, nil)
	run := runWaiter(t, f.h)(f.url(), "succeeded")
	if run.Output == nil || (*run.Output)["ok"] != true {
		t.Fatal(run)
	}
	after := f.read()
	if len(after.Attempts) != 7 {
		t.Fatal(after.Attempts)
	}
	for id, h := range after.Attempts {
		if len(h) != 1 || h[0].Status != "succeeded" {
			t.Fatal(id, h)
		}
		if old := before.Attempts[id]; len(old) > 0 && old[0].ID != h[0].ID {
			t.Fatal("attempt replaced", id)
		}
	}
}

// A replacement process reports an existing completion. No turn/start RPC
// is accepted, and the new generation can have the same number as the old one.
func TestDaemonReconcilesCompletedTurn(t *testing.T) {
	if os.Getenv("AMIDA_TEST_REATTACH") != "" {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			var req struct {
				ID     json.RawMessage
				Method string
			}
			checked(t, json.Unmarshal(scanner.Bytes(), &req))
			var result string
			switch req.Method {
			case "initialize":
				result = `{"userAgent":"fake"}`
			case "initialized":
				continue
			case "account/read":
				result = `{"requiresOpenaiAuth":false}`
			case "model/list":
				result = `{"data":[{"model":"one"}]}`
			case "thread/resume":
				result = `{"thread":{"id":"th","turns":[{"id":"tu","status":"completed","items":[{"type":"agentMessage","text":"{\"answer\":42}"}]}]}}`
			default:
				os.Exit(2)
			}
			fmt.Printf("{\"id\":%s,\"result\":%s}\n", req.ID, result)
		}
		os.Exit(0)
	}
	ctx := t.Context()
	f := openFixture(t, t.TempDir(), store.RunKey{})
	f.h.stop()
	f.key.RunID = uuid.New()
	key := f.key
	db := f.service.Store
	root, err := workspace.Create(filepath.Join(f.dir, "workspaces"), key.InstanceID.String(), key.RunID.String())
	checked(t, err)
	graph := engine.StartGraph(key.RunID.String(), "agent", map[string]any{})
	initial, err := engine.InitialState(graph)
	checked(t, err)
	def := json.RawMessage(`{"root":{"input":{},"output":{},"publish":{"answer":"${nodes.agent.output.answer}"},"start":"agent","nodes":[{"id":"agent","action":{"type":"agent","prompt":"answer"},"output":{"type":"object"}}]}}`)
	checked(t, db.CreateRun(ctx, key, def, initial, store.Event{Kind: "started"}))
	w, _ := graph.Take(time.Now())
	a := store.Attempt{ID: uuid.NewString(), NodeRunID: w.Run.ID, Status: store.AttemptRunning}
	state, err := engine.InitialState(graph)
	checked(t, err)
	state.Status = store.AttemptRunning
	state.Nodes = map[string]store.NodeState{w.Run.ID: {Status: store.AttemptRunning, NodeID: "agent"}}
	checked(t, db.UpdateRun(ctx, key, store.RunUpdate{ExpectedPosition: 1, State: state, Attempt: &a, Event: store.Event{Kind: "attempt_started"}}))
	checked(t, db.SaveSession(ctx, store.Session{InstanceID: key.InstanceID.String(), SessionKey: "scope", ThreadID: "th", DefaultModel: "one", DefaultEffort: "low"}))
	checked(t, db.ReserveTurn(ctx, store.TurnReservation{AttemptID: a.ID, ThreadID: "th", Generation: 1, Model: "one", Effort: "low", Cwd: root.Path()}))
	checked(t, db.BindTurn(ctx, a.ID, "tu"))
	checked(t, db.BeginHistory(ctx, key, graph.State.GraphRunID, w.Run.ID, a.ID))
	bin := t.TempDir()
	checked(t, os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/bin/sh\nexec \"$AMIDA_TEST_REATTACH\" -test.run=^TestDaemonReconcilesCompletedTurn$\n"), 0700))
	t.Setenv("PATH", bin)
	t.Setenv("AMIDA_TEST_REATTACH", os.Args[0])
	app := codex.NewSupervisor()
	app.Start(ctx)
	defer func() { checked(t, app.Stop()) }()
	f.h = handler(ctx, app, fstest.MapFS{}, api.NewAccess("example.com", "token", key.InstanceID), Config{Projects: f.service})
	run := runWaiter(t, f.h)(f.url(), "succeeded")
	f.h.stop()
	saved, err := db.CodexAttempt(ctx, a.ID)
	checked(t, err)
	if saved.Active != 0 || run.Output == nil || (*run.Output)["answer"] != float64(42) {
		t.Fatal(saved, run)
	}
	f.events("started attempt_started attempt_finished")
}
