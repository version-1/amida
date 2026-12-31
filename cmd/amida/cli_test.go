package main

import (
	"bufio"
	"context"
	"encoding/json"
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

func TestBinaryCLI(t *testing.T) {
	binary := os.Getenv("AMIDA_BINARY")
	if binary == "" {
		t.Skip("make test-go supplies AMIDA_BINARY")
	}
	home, dir := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	command := func(args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, binary, args...)
		c.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		return c
	}
	var port string
	serve := func(args ...string) func() {
		c := command(append(args, "--port", "0")...)
		c.Stderr = os.Stderr
		out, err := c.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Start(); err != nil {
			t.Fatal(err)
		}
		line, err := bufio.NewReader(out).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(strings.TrimSpace(line))
		if err != nil {
			t.Fatal(err)
		}
		port = u.Port()
		return func() {
			if err := c.Process.Signal(os.Interrupt); err != nil {
				t.Error(err)
			}
			if err := c.Wait(); err != nil {
				t.Error(err)
			}
		}
	}
	var scope []string
	call := func(wantErr string, dst any, args ...string) string {
		t.Helper()
		args = append(append(args, "--port", port), scope...)
		c := command(args...)
		var stderr strings.Builder
		c.Stderr = &stderr
		b, err := c.Output()
		if (err != nil) != (wantErr != "") || !strings.Contains(stderr.String(), wantErr) || strings.Contains(stderr.String(), "hidden-value") {
			t.Fatalf("%v: %v %s %s", args, err, b, stderr.String())
		}
		if dst != nil && json.Unmarshal(b, dst) != nil {
			t.Fatalf("%v: %s", args, b)
		}
		return string(b)
	}
	write := func(path, body string) {
		path = filepath.Join(dir, ".amida", path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pid, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	write("project.yaml", "id: "+pid.String()+"\n")
	var profile api.Profile
	func() {
		defer serve("--manage-projects")()
		call("", &profile, "project", "register", dir)
		if profile.Trusted || profile.ProjectId != pid {
			t.Fatal(profile)
		}
		call("", nil, "project", "list")
	}()
	stop := serve("--instance", profile.Path)
	defer func() { stop() }()
	scope = []string{"--instance", uuid.NewString()}
	call("403", nil, "workflow", "list")
	scope[1] = profile.InstanceId.String()
	call("", &profile, "project", "show")
	call("", &profile, "project", "trust")
	if !profile.Trusted {
		t.Fatal(profile)
	}
	write("workflows/example/run.yaml", `name: approval
root:
  input: {type: object}
  output: {type: object}
  publish:
    approved: ${nodes.ask.output.approved}
    name: ${nodes.name.output.value}
  start: ask
  nodes:
    - id: ask
      action: {type: human, prompt: "Approve?", wait_timeout_ms: 60000}
    - id: name
      action: {type: human, prompt: "Name?", input: {type: text, max_length: 3}}
  edges:
    - {from: ask, to: name}
`)
	var list []api.Workflow
	call("", &list, "workflow", "list")
	var run api.Run
	call("", &run, "run", "start", list[0].WorkflowId, strconv.Itoa(list[0].Version))
	var items []api.HumanRequest
	for until := time.Now().Add(3 * time.Second); len(items) == 0 && time.Now().Before(until); {
		call("", &items, "human", "list", run.RunId)
	}
	if len(items) != 1 {
		t.Fatal(items)
	}
	req := items[0]
	stop()
	stop = serve("--instance", profile.Path)
	call("", &items, "human", "list", run.RunId)
	if len(items) != 1 || items[0].RequestId != req.RequestId || !items[0].Deadline.Equal(*req.Deadline) {
		t.Fatal(items)
	}
	scope[1] = uuid.NewString()
	call("403", nil, "human", "approve", run.RunId, req.RequestId.String())
	scope[1] = profile.InstanceId.String()
	call("400", nil, "human", "answer", run.RunId, req.RequestId.String(), "yes")
	call("", nil, "human", "reject", run.RunId, req.RequestId.String())
	items = nil
	for until := time.Now().Add(3 * time.Second); len(items) == 0 && time.Now().Before(until); {
		call("", &items, "human", "list", run.RunId)
	}
	if len(items) != 1 || items[0].Input == nil || items[0].Input.Type != "text" || items[0].Input.MaxLength != 3 {
		t.Fatal(items)
	}
	textID := items[0].RequestId.String()
	stop()
	stop = serve("--instance", profile.Path)
	call("", &items, "human", "list", run.RunId)
	if len(items) != 1 || items[0].RequestId.String() != textID || items[0].Input == nil || items[0].Input.MaxLength != 3 {
		t.Fatal(items)
	}
	call("400", nil, "human", "approve", run.RunId, textID)
	for _, invalid := range []string{"", "　", "abcd"} {
		call("400", nil, "human", "answer", run.RunId, textID, invalid)
	}
	call("", nil, "human", "answer", run.RunId, textID, "🍎東京")
	call("409", nil, "human", "answer", run.RunId, textID, "abc")
	call("", &items, "human", "list", run.RunId)
	if len(items) != 0 {
		t.Fatal(items)
	}
	call("", &run, "run", "status", run.RunId)
	if run.Status != "succeeded" || run.Output == nil || (*run.Output)["approved"] != false || (*run.Output)["name"] != "🍎東京" {
		t.Fatal(run)
	}
	call("409", nil, "human", "approve", run.RunId, req.RequestId.String())
	launch := func(script string) string {
		write("workflows/example/run.yaml", `name: report
root:
  input: {type: object}
  output: {type: object}
  publish: {}
  start: write
  nodes:
    - id: write
      action:
        type: command
        command: /bin/sh
        args: ["-c", "`+script+`"]
      artifacts:
        - {name: report, path: report.txt}
`)
		var list []api.Workflow
		call("", &list, "workflow", "list")
		if len(list) != 1 {
			t.Fatal(list)
		}
		var run api.Run
		call("", &run, "run", "start", list[0].WorkflowId, strconv.Itoa(list[0].Version))
		return run.RunId
	}
	id := launch("sleep 1; printf hello > report.txt; echo '{}'")
	call("", nil, "run", "status", id)
	if !strings.Contains(call("", nil, "run", "follow", id), "succeeded") {
		t.Fatal("missing terminal snapshot")
	}
	var files []api.Artifact
	call("", &files, "artifact", "list")
	if len(files) != 1 || files[0].RunId.String() != id || call("", nil, "artifact", "get", files[0].Id.String()) != "hello" {
		t.Fatal(files)
	}
	id = launch("echo hidden-value >&2; exit 1")
	call("run failed", nil, "run", "follow", id)
	call("run failed", nil, "run", "status", id)
	id = launch("sleep 10")
	call("", nil, "run", "cancel", id)
	call("run cancelled", nil, "run", "status", id)
	tokens, _ := filepath.Glob(filepath.Join(home, ".amida", "run", port+"-*.token"))
	if len(tokens) != 1 {
		t.Fatal("missing token")
	}
	if err := os.WriteFile(tokens[0], []byte("hidden-value"), 0600); err != nil {
		t.Fatal(err)
	}
	call("401", nil, "workflow", "list")
}
