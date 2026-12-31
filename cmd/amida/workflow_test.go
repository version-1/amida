package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/api"
)

type binaryProject struct {
	t                               *testing.T
	ctx                             context.Context
	binary, home, base, port, token string
	profile                         api.Profile
	daemon                          *exec.Cmd
}

func checkBinary(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newBinaryProject(t *testing.T, mock bool) *binaryProject {
	binary := os.Getenv("AMIDA_BINARY")
	if binary == "" {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			t.Fatal("make test-go must supply AMIDA_BINARY")
		}
		t.Skip("make test-go supplies AMIDA_BINARY")
	}
	binary, err := filepath.Abs(binary)
	checkBinary(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	p := &binaryProject{t: t, binary: binary, home: t.TempDir(), ctx: ctx}
	dir := t.TempDir()
	t.Cleanup(p.stop)
	id, err := uuid.NewV7()
	checkBinary(t, err)
	checkBinary(t, os.Mkdir(filepath.Join(dir, ".amida"), 0700))
	checkBinary(t, os.WriteFile(filepath.Join(dir, ".amida", "project.yaml"), []byte("id: "+id.String()+"\n"), 0600))
	p.start("--manage-projects")
	p.cli(&p.profile, "project", "register", dir)
	p.stop()
	if mock {
		node, err := exec.LookPath("node")
		checkBinary(t, err)
		checkBinary(t, os.Symlink(node, filepath.Join(p.home, "node")))
		script, err := os.ReadFile("testdata/codex.cjs")
		checkBinary(t, err)
		checkBinary(t, os.WriteFile(filepath.Join(p.home, "codex"), script, 0700))
	}
	p.start("--instance", p.profile.Path)
	p.cli(&p.profile, "project", "trust")
	return p
}

func (p *binaryProject) command(args ...string) *exec.Cmd {
	cmd := exec.CommandContext(p.ctx, p.binary, args...)
	cmd.Dir = p.home
	cmd.Env = []string{"HOME=" + p.home, "PATH=" + p.home}
	cmd.Stderr = os.Stderr
	return cmd
}

func (p *binaryProject) start(args ...string) {
	t := p.t
	cmd := p.command(append(args, "--port", "0")...)
	out, err := cmd.StdoutPipe()
	checkBinary(t, err)
	checkBinary(t, cmd.Start())
	p.daemon = cmd
	line, err := bufio.NewReader(out).ReadString('\n')
	checkBinary(t, err)
	u, err := url.Parse(strings.TrimSpace(line))
	checkBinary(t, err)
	if u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		t.Fatalf("unexpected daemon address %s", u)
	}
	p.base, p.port = u.String()+"/api/v1/", u.Port()
	files, err := filepath.Glob(filepath.Join(p.home, ".amida", "run", p.port+"-*.token"))
	checkBinary(t, err)
	if len(files) != 1 {
		t.Fatalf("expected one token for port %s", p.port)
	}
	token, err := os.ReadFile(files[0])
	checkBinary(t, err)
	p.token = string(token)
}

func (p *binaryProject) stop() {
	if p.daemon == nil {
		return
	}
	cmd := p.daemon
	p.daemon = nil
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		p.t.Error(err)
	}
	if err := cmd.Wait(); err != nil {
		p.t.Error(err)
	}
}

func (p *binaryProject) cli(dst any, args ...string) {
	p.t.Helper()
	args = append(args, "--port", p.port)
	if p.profile.InstanceId != uuid.Nil {
		args = append(args, "--instance", p.profile.InstanceId.String())
	}
	data, err := p.command(args...).Output()
	checkBinary(p.t, err)
	if dst != nil {
		checkBinary(p.t, json.Unmarshal(data, dst))
	}
}

func (p *binaryProject) request(path string, body any, cursor int) *http.Response {
	p.t.Helper()
	method := "GET"
	var buf bytes.Buffer
	if body != nil {
		method = "POST"
		checkBinary(p.t, json.NewEncoder(&buf).Encode(body))
	}
	req, err := http.NewRequestWithContext(p.ctx, method, p.base+path, &buf)
	checkBinary(p.t, err)
	req.Header.Set("Authorization", "Bearer "+p.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cursor > 0 {
		req.Header.Set("Last-Event-ID", strconv.Itoa(cursor))
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	checkBinary(p.t, err)
	return res
}

func (p *binaryProject) rest(path string, body any, status int, dst any) string {
	p.t.Helper()
	res := p.request(path, body, 0)
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	checkBinary(p.t, err)
	if res.StatusCode != status {
		p.t.Fatalf("%s: got %s, want %d: %s", path, res.Status, status, data)
	}
	if dst != nil {
		checkBinary(p.t, json.Unmarshal(data, dst))
	}
	return string(data)
}

func (p *binaryProject) save(name string) api.Workflow {
	data, err := os.ReadFile("testdata/" + name + ".yaml")
	checkBinary(p.t, err)
	p.rest("projects/"+p.profile.InstanceId.String()+"/file?path=workflows/"+name+".yaml", api.NewFile{Content: string(data)}, 200, nil)
	var list []api.Workflow
	p.cli(&list, "workflow", "list")
	if len(list) != 1 || list[0].ProjectId != p.profile.ProjectId.String() {
		p.t.Fatalf("saved workflows: %+v", list)
	}
	return list[0]
}

func (p *binaryProject) await(path string, dst any, ready func() bool) {
	p.t.Helper()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(10 * time.Second)
	for {
		last := p.rest(path, nil, 200, dst)
		if ready() {
			return
		}
		select {
		case <-timeout:
			p.t.Fatalf("timeout waiting for %s: %s", path, last)
		case <-ticker.C:
		}
	}
}

func TestBinaryWorkflowWithoutCodex(t *testing.T) {
	p := newBinaryProject(t, false)
	w := p.save("local")
	var status api.CodexStatus
	p.await("codex", &status, func() bool { return status.State == "backoff" || status.State == "manual" })
	var run api.Run
	p.cli(&run, "run", "start", w.WorkflowId, strconv.Itoa(w.Version))
	p.await("runs/"+run.RunId, &run, func() bool { return run.Status == "succeeded" })
	if run.Output == nil || (*run.Output)["result"] != "offline" {
		t.Fatalf("local run: %+v", run)
	}
}

func (p *binaryProject) subscribe(id string, cursor int) *http.Response {
	p.t.Helper()
	res := p.request("runs/"+id+"/events", nil, cursor)
	p.t.Cleanup(func() { _ = res.Body.Close() })
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		p.t.Fatalf("SSE: %s", res.Status)
	}
	return res
}

func (p *binaryProject) events(res *http.Response, id string, cursor, end int) []string {
	p.t.Helper()
	defer func() { _ = res.Body.Close() }()
	scan := bufio.NewScanner(res.Body)
	var kinds []string
	for cursor < end {
		var event api.RunEvent
		var sseID string
		for {
			if !scan.Scan() {
				p.t.Fatalf("SSE stopped after %d of %d: %v", cursor, end, scan.Err())
			}
			line := scan.Text()
			if line == "" {
				break
			}
			if value, ok := strings.CutPrefix(line, "id: "); ok {
				sseID = value
			}
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				checkBinary(p.t, json.Unmarshal([]byte(data), &event))
			}
		}
		cursor++
		if sseID != strconv.Itoa(cursor) || event.EventId != cursor || event.RunId != id || event.Type == "" {
			p.t.Fatalf("event %d: id=%q %+v", cursor, sseID, event)
		}
		kinds = append(kinds, event.Type)
	}
	return kinds
}

func TestBinaryWorkflowRestore(t *testing.T) {
	p := newBinaryProject(t, true)
	w := p.save("review")
	var status api.CodexStatus
	p.await("codex", &status, func() bool { return status.State == "ready" })
	var run api.Run
	p.rest("workflows/"+w.WorkflowId+"/runs", api.StartRunJSONBody{Version: w.Version}, 201, &run)
	id := run.RunId
	path := "runs/" + id
	var pending []api.HumanRequest
	p.await(path+"/approvals", &pending, func() bool { return len(pending) == 1 })
	ask := pending[0]
	if ask.Input == nil || ask.Input.MaxLength != 3 || ask.Prompt != "Name?" {
		t.Fatalf("request: %+v", ask)
	}
	p.rest(path, nil, 200, &run)
	if run.Status != "waiting" || run.EventPosition < 2 {
		t.Fatalf("waiting: %+v", run)
	}
	// Disconnect before consuming the waiting event. The new listener must replay it.
	kinds := p.events(p.subscribe(id, 0), id, 0, run.EventPosition-1)
	p.stop()
	p.start("--instance", p.profile.Path)
	stream := p.subscribe(id, len(kinds))
	pending = nil
	p.cli(&pending, "human", "list", id)
	if len(pending) != 1 || pending[0].RequestId != ask.RequestId {
		t.Fatalf("restored requests: %+v", pending)
	}
	reply := path + "/approvals/" + ask.RequestId.String()
	p.rest(reply, api.HumanValue{Value: "long"}, 400, nil)
	var waiting api.Run
	p.rest(path, nil, 200, &waiting)
	if waiting.Status != "waiting" || waiting.EventPosition != run.EventPosition {
		t.Fatalf("rejected response changed run: %+v", waiting)
	}
	p.cli(nil, "human", "answer", id, ask.RequestId.String(), "🍎東京")
	p.rest(reply, api.HumanValue{Value: "abc"}, 409, nil)
	p.await(path, &run, func() bool { return run.Status == "succeeded" })
	if run.Output == nil || (*run.Output)["answer"] != "🍎東京" || (*run.Output)["verdict"] != "ok" {
		t.Fatalf("output: %v", run.Output)
	}
	kinds = append(kinds, p.events(stream, id, len(kinds), run.EventPosition)...)
	var history []api.RunChange
	p.rest(path+"/history", nil, 200, &history)
	if len(history) != len(kinds) {
		t.Fatalf("history: %+v SSE: %v", history, kinds)
	}
	for i, h := range history {
		if h.Position != i+1 || h.Kind != kinds[i] {
			t.Fatalf("change %d: %+v SSE: %v", i, h, kinds)
		}
	}
	const sequence = "started attempt_started attempt_started attempt_finished attempt_started attempt_waiting human_responded attempt_finished"
	if strings.Join(kinds, " ") != sequence {
		t.Fatalf("unexpected execution sequence: %v", kinds)
	}
	p.checkReport(run)
}

func (p *binaryProject) checkReport(run api.Run) {
	t := p.t
	var attempts []api.AttemptHistory
	p.rest("runs/"+run.RunId+"/history/attempts", nil, 200, &attempts)
	if len(attempts) != 1 || attempts[0].ThreadId != "review-thread" || attempts[0].TurnId != "write-turn" || attempts[0].Status != "succeeded" {
		t.Fatalf("agent attempts: %+v", attempts)
	}
	turns, err := os.ReadFile(filepath.Join(p.home, "turns"))
	checkBinary(t, err)
	if string(turns) != "start\n" {
		t.Fatalf("turn/start calls: %q", turns)
	}
	ref, ok := (*run.Output)["report"].(map[string]any)
	if !ok {
		t.Fatalf("report: %v", (*run.Output)["report"])
	}
	var artifacts []api.Artifact
	p.rest("artifacts", nil, 200, &artifacts)
	if len(artifacts) != 1 || artifacts[0].Id.String() != ref["artifact_id"] ||
		artifacts[0].RunId.String() != run.RunId || artifacts[0].NodeRunId != attempts[0].NodeRunId || artifacts[0].NodeRunId == "" {
		t.Fatalf("artifacts: %+v, report: %v, attempt: %+v", artifacts, ref, attempts[0])
	}
	if got := p.rest("artifacts/"+artifacts[0].Id.String()+"/content", nil, 200, nil); got != "local report" {
		t.Fatalf("report content: %q", got)
	}
}
