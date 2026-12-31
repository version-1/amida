package action

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/version-1/amida/internal/workflow"
)

func attempt(t *testing.T, d Definition) Attempt {
	t.Helper()
	v, err := workflow.NewValues("run", map[string]any{"topic": "example"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return Attempt{ID: "attempt-1", Workspace: t.TempDir(), Action: d, Values: v}
}

func schema(t *testing.T, doc any) *workflow.Schema {
	t.Helper()
	s, err := workflow.CompileSchema(doc)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func check(t *testing.T, r Result, f Failure, want any) {
	t.Helper()
	if r.AttemptID != "attempt-1" || r.Canceled || r.Failure != f || !reflect.DeepEqual(r.Output, want) {
		t.Fatalf("unexpected result %#v, want failure %q output %#v", r, f, want)
	}
}

func TestChild(t *testing.T) {
	if len(os.Args) < 4 || os.Args[2] != "--" {
		return
	}
	if err := os.WriteFile("started", nil, 0600); err != nil {
		os.Exit(2)
	}
	switch os.Args[3] {
	case "echo":
		var input map[string]any
		if json.NewDecoder(os.Stdin).Decode(&input) != nil {
			os.Exit(3)
		}
		if err := json.NewEncoder(os.Stdout).Encode([]any{input, os.Args[4:]}); err != nil {
			os.Exit(4)
		}
	case "exit":
		_, _ = io.Copy(os.Stderr, os.Stdin)
		os.Exit(7)
	case "wait":
		time.Sleep(10 * time.Second)
	case "invalid":
		fmt.Print("{} {}")
	case "overflow":
		fmt.Print(strings.Repeat(" ", maxOutput+1))
	}
	os.Exit(0)
}

func child(t *testing.T, mode string, args ...string) Attempt {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return attempt(t, Definition{Type: "command", Command: exe, Args: append([]string{"-test.run=^TestChild$", "--", mode}, args...)})
}

func TestCommand(t *testing.T) {
	args := []string{"a b", "$(touch injected)", "; echo *", "$HOME", "'quoted'", "", "改行\n"}
	a := child(t, "echo", args...)
	a.Input = workflow.Bindings{"topic": "${input.topic}"}
	a.OutputSchema = schema(t, map[string]any{"type": "array"})
	var want []any
	for _, arg := range args {
		want = append(want, arg)
	}
	check(t, Executor{}.Run(t.Context(), a), "", []any{map[string]any{"topic": "example"}, want})
	if _, err := os.Stat(filepath.Join(a.Workspace, "started")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.Workspace, "injected")); !os.IsNotExist(err) {
		t.Fatal("shell expansion")
	}
	for mode, f := range map[string]Failure{"exit": Execution, "invalid": Validation, "overflow": Validation} {
		check(t, Executor{}.Run(t.Context(), child(t, mode)), f, nil)
	}
}

func TestInvalidInputSkipsCommand(t *testing.T) {
	a := child(t, "echo")
	a.InputSchema = schema(t, map[string]any{"required": []any{"missing"}})
	check(t, Executor{}.Run(t.Context(), a), Validation, nil)
	if _, err := os.Stat(filepath.Join(a.Workspace, "started")); !os.IsNotExist(err) {
		t.Fatal("command ran")
	}
}

func TestCommandCancel(t *testing.T) {
	a := child(t, "wait")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan Result, 1)
	go func() { done <- Executor{}.Run(ctx, a) }()
	for {
		if _, err := os.Stat(filepath.Join(a.Workspace, "started")); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("child did not start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	expectCanceled(t, done)
}

func expectCanceled(t *testing.T, done <-chan Result) {
	t.Helper()
	select {
	case r := <-done:
		if r != (Result{AttemptID: "attempt-1", Canceled: true}) {
			t.Fatal(r)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("did not stop")
	}
}

func endpoint(t *testing.T, h http.HandlerFunc) Attempt {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return attempt(t, Definition{Type: "http", Method: "POST", URL: s.URL})
}

func TestHTTP(t *testing.T) {
	for _, tc := range []struct {
		status  int
		body    string
		failure Failure
		output  any
	}{
		{200, `{"ok":true}`, "", map[string]any{"ok": true}},
		{204, "", "", nil},
		{200, "{", Validation, nil},
		{200, "null true", Validation, nil},
		{429, "invalid", RateLimit, nil},
		{403, "", Permission, nil},
		{400, "", Execution, nil},
		{503, "", Transient, nil},
		{504, "", Timeout, nil},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			a := endpoint(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			check(t, Executor{}.Run(t.Context(), a), tc.failure, tc.output)
		})
	}
}

func TestTransportFailure(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	s.Close()
	a := attempt(t, Definition{Type: "http", Method: "GET", URL: s.URL})
	check(t, Executor{}.Run(t.Context(), a), Transient, nil)
}

func TestExactJSONNumber(t *testing.T) {
	const id = "9007199254740993"
	a := endpoint(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprintln(w, id) })
	a.OutputSchema = schema(t, map[string]any{"const": json.Number(id)})
	check(t, Executor{}.Run(t.Context(), a), "", json.Number(id))
}

func TestHTTPInterrupt(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	a := endpoint(t, func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		close(started)
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(5 * time.Second):
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan Result, 1)
	go func() { done <- Executor{}.Run(ctx, a) }()
	select {
	case <-started:
		cancel()
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	expectCanceled(t, done)
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("server did not observe cancellation")
	}
}

func TestDeadline(t *testing.T) {
	a := endpoint(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	check(t, Executor{}.Run(ctx, a), Timeout, nil)
}

func TestSecretsAndValidation(t *testing.T) {
	const secret = "private-value"
	var calls atomic.Int32
	a := endpoint(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || string(data) != `{"token":"private-value"}` {
			t.Error("unexpected request")
		}
		switch r.URL.Path {
		case "/echo":
			_, _ = fmt.Fprint(w, `[{"key":"prefix private\u002dvalue"}]`)
		case "/key":
			_, _ = fmt.Fprint(w, `{"private-value":true}`)
		default:
			_, _ = fmt.Fprint(w, `{"ok":true}`)
		}
	})
	a.Input = workflow.Bindings{"token": map[string]any{"secret": "TOKEN"}}
	lookups := 0
	e := Executor{Lookup: func(name string) (string, bool) { lookups++; return secret, name == "TOKEN" }}
	check(t, Executor{}.Run(t.Context(), a), Permission, nil)
	a.InputSchema = schema(t, false)
	check(t, e.Run(t.Context(), a), Validation, nil)
	if calls.Load() != 0 {
		t.Fatal("invalid request sent")
	}
	a.InputSchema = nil
	check(t, e.Run(t.Context(), a), "", map[string]any{"ok": true})
	a.OutputSchema = schema(t, map[string]any{"required": []any{"absent"}})
	check(t, e.Run(t.Context(), a), Validation, nil)
	a.OutputSchema = nil
	base := a.Action.URL
	for _, path := range []string{"/echo", "/key"} {
		a.Action.URL = base + path
		check(t, e.Run(t.Context(), a), Validation, nil)
	}
	if lookups != 5 || calls.Load() != 4 {
		t.Fatal(lookups, calls.Load())
	}
	for mode, f := range map[string]Failure{"echo": Validation, "exit": Execution} {
		c := child(t, mode)
		c.Input = a.Input
		check(t, e.Run(t.Context(), c), f, nil)
	}
}

func TestInvalidDefinition(t *testing.T) {
	for _, d := range []Definition{
		{Type: "agent"}, {Type: "command", Command: " "}, {Type: "command", Command: "echo", Args: []string{"\x00"}},
		{Type: "http", Method: "POST", URL: "/relative"}, {Type: "http", Method: "GET", URL: "file:///local"},
		{Type: "http", Method: "TRACE", URL: "https://example.org"},
	} {
		if d.Validate() == nil {
			t.Fatal(d)
		}
	}
}

func TestNoRedirect(t *testing.T) {
	a := endpoint(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "other") {
			t.Error("followed redirect")
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	})
	check(t, Executor{}.Run(t.Context(), a), Execution, nil)
}
