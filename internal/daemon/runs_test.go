package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/api"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestSavedWorkflow(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	service := project.Service{Store: db}
	create := func() routes {
		p, err := service.Create(ctx, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return handler(ctx, nil, fstest.MapFS{}, api.NewAccess("example.com", "token", p.ID), Config{Projects: service})
	}
	foreign := create()
	defer foreign.stop()
	p, err := service.Create(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := handler(ctx, nil, fstest.MapFS{}, api.NewAccess("example.com", "token", p.ID), Config{Projects: service})
	defer h.stop()
	endpoint, arrived, release, stopped := runEndpoint()
	defer endpoint.Close()
	const path = "workflows/example/run.yaml"
	definition := fmt.Sprintf(`name: report
root:
  input:
    type: object
    required: [topic]
    properties:
      topic: {type: string}
  output: {type: object}
  publish:
    copy: ${nodes.send.artifacts.copy}
    answer: ${nodes.send.output.reply}
    report: ${nodes.write.artifacts.report}
    files: ${nodes.write.artifacts.files}
  start: write
  nodes:
    - id: write
      input:
        text: ${input.topic}
      action:
        type: command
        command: /bin/sh
        args: ["-c", "cat > report.txt; echo '{\"files\":[\"report.txt\"]}'"]
      artifacts:
        - {name: report, path: report.txt}
        - {name: files, from: '${output.files}'}
    - id: send
      input:
        paths: ${nodes.write.output.files}
        source: ${nodes.write.artifacts.report}
      artifacts:
        - {name: copy, path: report.txt}
      action: {type: http, method: POST, url: "%s"}
  edges:
    - {from: write, to: send}
`, endpoint.URL)
	_, err = service.SaveFile(ctx, p.ID, path, definition, "")
	if err != nil {
		t.Fatal(err)
	}
	request := runRequester(t)
	var list []api.Workflow
	request(h, "GET", "workflows", "", 200, &list)
	if len(list) != 1 || list[0].ProjectId != p.ProjectID.String() {
		t.Fatal(list)
	}
	wf := list[0]
	start := "workflows/" + wf.WorkflowId + "/runs"
	body := fmt.Sprintf(`{"version":%d,"input":{"topic":"hello"}}`, wf.Version)
	request(h, "POST", start, body, 403, nil)
	if _, err = service.Trust(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	request(h, "POST", start, fmt.Sprintf(`{"version":%d,"input":{}}`, wf.Version), 400, nil)
	request(h, "POST", start, fmt.Sprintf(`{"version":%d}`, wf.Version+1), 409, nil)
	ids, err := db.RunIDs(ctx, p.ID)
	if err != nil || len(ids) != 0 {
		t.Fatal(ids, err)
	}
	if _, err = os.Stat(filepath.Join(dir, "workspaces", p.ID.String())); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("workspace created before validation", err)
	}
	launch := func() string {
		t.Helper()
		var run api.Run
		request(h, "POST", start, body, 201, &run)
		if run.EventPosition != 1 || run.Status != "ready" {
			t.Fatal(run)
		}
		url := "runs/" + run.RunId
		select {
		case b := <-arrived:
			if !strings.HasPrefix(b, `{"paths":["report.txt"],"source":{"artifact_id":"`) {
				t.Fatal(b)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("HTTP not reached", request(h, "GET", url, "", 200, nil))
		}
		return url
	}
	wait := runWaiter(t, h)
	url := launch()
	for _, suffix := range []string{"", "/history"} {
		request(foreign, "GET", url+suffix, "", 404, nil)
	}
	request(foreign, "POST", url+"/cancel", "", 404, nil)
	if request(foreign, "GET", "runs", "", 200, nil) != "[]" {
		t.Fatal("foreign list")
	}
	release <- true
	run := wait(url, "succeeded")
	if run.Output == nil || (*run.Output)["answer"] != "received" {
		t.Fatal(run)
	}
	id := (*run.Output)["report"].(map[string]any)["artifact_id"].(string)
	if _, err = uuid.Parse(id); err != nil || len((*run.Output)["files"].([]any)) != 1 {
		t.Fatal(run.Output)
	}
	copyID := (*run.Output)["copy"].(map[string]any)["artifact_id"].(string)
	var meta api.Artifact
	request(h, "GET", "artifacts/"+copyID, "", 200, &meta)
	if len(meta.InputIds) != 1 || meta.InputIds[0].String() != id {
		t.Fatal(meta)
	}
	content := "artifacts/" + id + "/content"
	if got := request(h, "GET", content, "", 200, nil); got != `{"text":"hello"}` {
		t.Fatal(got)
	}
	request(foreign, "GET", content, "", 404, nil)
	var changes []api.RunChange
	request(h, "GET", url+"/history", "", 200, &changes)
	if len(changes) != 5 || changes[4].Position != run.EventPosition || *changes[4].Status != "succeeded" {
		t.Fatal(changes)
	}
	url = launch()
	request(h, "POST", url+"/cancel", "", 202, nil)
	wait(url, "cancelled")
	request(h, "POST", url+"/cancel", "", 202, nil)
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP still running")
	}
	url = launch()
	release <- false
	if wait(url, "failed").Output != nil {
		t.Fatal("failed run published output")
	}
	var runs []api.Run
	request(h, "GET", "runs", "", 200, &runs)
	if len(runs) != 3 {
		t.Fatal(runs)
	}

	key := store.RunKey{RunID: uuid.New(), InstanceID: p.ID}
	if err := db.CreateRun(ctx, key, json.RawMessage(`{}`), store.RunState{Status: "running"}, store.Event{Kind: "started"}); err != nil {
		t.Fatal(err)
	}
	request(h, "POST", "runs/"+key.RunID.String()+"/cancel", "", 409, nil)
}

func TestHumanDaemonRestart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	service := project.Service{Store: db}
	create := func() routes {
		p, err := service.Create(ctx, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return handler(ctx, nil, fstest.MapFS{}, api.NewAccess("example.com", "token", p.ID), Config{Projects: service})
	}
	foreign := create()
	defer foreign.stop()
	p, err := service.Create(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := handler(ctx, nil, fstest.MapFS{}, api.NewAccess("example.com", "token", p.ID), Config{Projects: service})
	defer func() { h.stop() }()
	const path = "workflows/example/run.yaml"
	definition := `name: review
root:
  input: {type: object}
  output: {type: object}
  publish:
    approved: ${nodes.ask.output.approved}
  start: ask
  nodes:
    - id: ask
      action: {type: human, prompt: "Approve?", wait_timeout_ms: 60000}
`
	if _, err = service.SaveFile(ctx, p.ID, path, definition, ""); err != nil {
		t.Fatal(err)
	}
	request := runRequester(t)
	var list []api.Workflow
	request(h, "GET", "workflows", "", 200, &list)
	if len(list) != 1 || list[0].ProjectId != p.ProjectID.String() {
		t.Fatal(list)
	}
	wf := list[0]
	start := "workflows/" + wf.WorkflowId + "/runs"
	body := fmt.Sprintf(`{"version":%d,"input":{"topic":"hello"}}`, wf.Version)
	request(h, "POST", start, body, 403, nil)
	if _, err = service.Trust(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	var run api.Run
	request(h, "POST", start, body, 201, &run)
	url := "runs/" + run.RunId
	var items []api.HumanRequest
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until) && len(items) == 0; {
		request(h, "GET", url+"/approvals", "", 200, &items)
		time.Sleep(time.Millisecond)
	}
	if len(items) != 1 {
		t.Fatal(items)
	}
	first := items[0]
	request(h, "POST", url+"/approvals/"+first.RequestId.String(), `{"approved":null}`, 400, nil)
	request(foreign, "POST", url+"/approvals/"+first.RequestId.String(), `{"approved":true}`, 404, nil)
	h.stop()
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	service.Store = db
	h = handler(ctx, nil, fstest.MapFS{}, api.NewAccess("example.com", "token", p.ID), Config{Projects: service})
	request(h, "GET", url+"/approvals", "", 200, &items)
	if len(items) != 1 || first.RequestId != items[0].RequestId || !first.Deadline.Equal(*items[0].Deadline) {
		t.Fatal(items)
	}
	request(h, "POST", url+"/approvals/"+first.RequestId.String(), `{"approved":false}`, 204, nil)
	request(h, "GET", url, "", 200, &run)
	if run.Status != "succeeded" || run.Output == nil || (*run.Output)["approved"] != false {
		t.Fatal(run)
	}
}

type runRequest func(routes, string, string, string, int, any) string

func runRequester(t *testing.T) runRequest {
	ctx := t.Context()
	return func(router routes, method, url, body string, status int, dst any) string {
		t.Helper()
		client, disconnect := context.WithCancel(ctx)
		req := httptest.NewRequestWithContext(client, method, "/api/v1/"+url, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		disconnect()
		if rec.Code != status {
			t.Fatalf("%s %s: %d %s", method, url, rec.Code, rec.Body.String())
		}
		if dst != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Body.String()
	}
}

func runWaiter(t *testing.T, h routes) func(string, string) api.Run {
	request := runRequester(t)
	return func(url, status string) api.Run {
		t.Helper()
		var run api.Run
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end); {
			request(h, "GET", url, "", 200, &run)
			if run.Status == status {
				return run
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("want %s: %+v", status, run)
		return run
	}
}

func runEndpoint() (*httptest.Server, <-chan string, chan<- bool, <-chan struct{}) {
	arrived := make(chan string, 3)
	release := make(chan bool, 2)
	stopped := make(chan struct{}, 3)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		arrived <- string(b)
		select {
		case ok := <-release:
			if !ok {
				w.WriteHeader(400)
				return
			}
			_, _ = io.WriteString(w, `{"reply":"received"}`)
		case <-r.Context().Done():
			stopped <- struct{}{}
		case <-time.After(5 * time.Second):
			w.WriteHeader(500)
		}
	}))
	return endpoint, arrived, release, stopped
}

func TestSavedChildGraphs(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	service := project.Service{Store: db}
	p, err := service.Create(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := handler(ctx, nil, fstest.MapFS{}, api.NewAccess("example.com", "token", p.ID), Config{Projects: service})
	defer h.stop()
	endpoint, arrived, release, stopped := runEndpoint()
	defer endpoint.Close()

	if _, err = service.Trust(ctx, p.ID, true); err != nil {
		t.Fatal(err)
	}
	request, wait := runRequester(t), runWaiter(t, h)
	save := func(path, data, base string) string {
		t.Helper()
		f, err := service.SaveFile(ctx, p.ID, path, data, base)
		if err != nil {
			t.Fatal(err)
		}
		return f.Version
	}
	save("workflows/run.yaml", fmt.Sprintf(`name: nested
max_parallel: 1
root:
  input: {}
  output: {}
  publish:
    report: ${nodes.call.output.report}
    result: ${nodes.check.output}
  start: write
  nodes:
    - id: write
      action: {type: command, command: /bin/sh, args: ["-c", "echo parent > marker; echo null"]}
    - id: call
      action:
        type: graph
        workspace: inherit
        inline:
          input: {}
          output: {}
          publish: {report: '${nodes.call.output.report}'}
          start: write
          nodes:
            - id: write
              action: {type: http, method: GET, url: "%s"}
            - id: mark
              action: {type: command, command: /bin/sh, args: ["-c", "grep -qx parent marker && echo inherited > marker && echo null"]}
            - id: call
              input: {value: '${nodes.write.output.reply}'}
              action: {type: graph, workspace: isolated, shared: {path: graphs/report.yaml, version: latest}}
          edges: [{from: write, to: mark}, {from: mark, to: call}]
    - id: check
      action: {type: command, command: /bin/sh, args: ["-c", "grep -qx inherited marker && echo true"]}
  edges: [{from: write, to: call}, {from: call, to: check}]
`, endpoint.URL), "")
	var list []api.Workflow
	request(h, "GET", "workflows", "", 200, &list)
	start := "workflows/" + list[0].WorkflowId + "/runs"
	body := fmt.Sprintf(`{"version":%d}`, list[0].Version)
	request(h, "POST", start, body, 400, nil)
	if ids, err := db.RunIDs(ctx, p.ID); err != nil || len(ids) != 0 {
		t.Fatal(ids, err)
	}
	const path = "graphs/report.yaml"
	const shared = `input: {required: [value]}
output: {required: [report]}
publish: {report: '${nodes.write.artifacts.report}'}
start: write
nodes:
  - id: write
    input: {text: '${input.value}'}
    input_schema: {required: [text]}
    output: {type: boolean}
    action: {type: command, command: /bin/sh, args: ["-c", "grep -qx inherited marker && cat > marker && echo true"]}
    artifacts: [{name: report, path: marker}]
`
	version := save(path, strings.Replace(shared, "command: /bin/sh", "command: ' '", 1), "")
	request(h, "POST", start, body, 400, nil)
	if ids, err := db.RunIDs(ctx, p.ID); err != nil || len(ids) != 0 {
		t.Fatal(ids, err)
	}
	version = save(path, shared, version)
	launch := func() string {
		t.Helper()
		var run api.Run
		request(h, "POST", start, body, 201, &run)
		url := "runs/" + run.RunId
		select {
		case <-arrived:
		case <-time.After(4 * time.Second):
			t.Fatal(request(h, "GET", url, "", 200, nil))
		}
		return url
	}
	url := launch()
	save(path, strings.Replace(shared, "echo true", "exit 1", 1), version)
	release <- true
	run := wait(url, "succeeded")
	if run.Output == nil || (*run.Output)["result"] != true {
		t.Fatal(run)
	}
	snap, err := db.ReadRun(ctx, store.RunKey{InstanceID: p.ID, RunID: uuid.MustParse(run.RunId)})
	if err != nil {
		t.Fatal(err)
	}
	// Root and inline each call once, and the shared graph runs one leaf.
	if len(snap.Attempts) != 7 {
		t.Fatalf("unexpected node runs: %d", len(snap.Attempts))
	}
	for id, attempts := range snap.Attempts {
		if len(attempts) != 1 {
			t.Fatalf("%s: got %d attempts", id, len(attempts))
		}
	}
	id := (*run.Output)["report"].(map[string]any)["artifact_id"].(string)
	if got := request(h, "GET", "artifacts/"+id+"/content", "", 200, nil); got != `{"text":"received"}` {
		t.Fatal(got)
	}
	url = launch()
	release <- true
	if wait(url, "failed").Output != nil {
		t.Fatal("failed child published output")
	}
	url = launch()
	request(h, "POST", url+"/cancel", "", 202, nil)
	if wait(url, "cancelled").Output != nil {
		t.Fatal("cancelled child published output")
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("child HTTP still running")
	}
}
