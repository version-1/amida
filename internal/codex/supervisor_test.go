package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFakeAppServer(t *testing.T) {
	mode := os.Getenv("AMIDA_FAKE_SERVER")
	if mode == "" {
		return
	}
	lock := os.Getenv("AMIDA_LOCK")
	if err := os.Mkdir(lock, 0700); err != nil {
		_ = os.WriteFile(lock+".overlap", nil, 0600)
		os.Exit(2)
	}
	defer func() { _ = os.Remove(lock) }()
	fmt.Fprintln(os.Stderr, "Bearer secret-credential")
	r := bufio.NewScanner(os.Stdin)
	for r.Scan() {
		var req struct {
			ID     int
			Method string
			Params map[string]any
		}
		if json.Unmarshal(r.Bytes(), &req) != nil {
			return
		}
		var result string
		switch req.Method {
		case "initialize":
			result = `{"userAgent":"fake"}`
			if mode == "invalid" {
				result = "{}"
			}
		case "initialized":
			continue
		case "account/read":
			result = `{"account":{"type":"chatgpt","email":"secret-email","token":"secret-token"},"requiresOpenaiAuth":true}`
			if mode == "signed-out" {
				result = `{"account":null,"requiresOpenaiAuth":true}`
			}
		case "model/list":
			result = `{"data":[{"model":"one","supportedReasoningEfforts":[{"reasoningEffort":"high"}]}],"nextCursor":"next"}`
			if req.Params["cursor"] == "next" {
				result = `{"data":[{"model":"two"}]}`
			}
		default:
			continue
		}
		fmt.Printf("{\"id\":%d,\"result\":%s}\n", req.ID, result)
		if mode == "crash" && req.Params["cursor"] == "next" {
			// EOF precedes exit. Keep the lock through the retry delay.
			_ = os.Stdout.Close()
			time.Sleep(40 * time.Millisecond)
			_ = os.Remove(lock)
			os.Exit(3)
		}
	}
	_ = os.Remove(lock)
	os.Exit(0)
}

func fakeSupervisor(t *testing.T, mode string) (*Supervisor, *atomic.Int32) {
	t.Helper()
	s := NewSupervisor()
	s.delay = time.Millisecond
	lock := filepath.Join(t.TempDir(), "child")
	count := new(atomic.Int32)
	s.command = func() *exec.Cmd {
		count.Add(1)
		if mode == "missing" {
			return exec.Command(lock + ".missing")
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestFakeAppServer$")
		cmd.Env = append(os.Environ(), "AMIDA_FAKE_SERVER="+mode, "AMIDA_LOCK="+lock, "GORACE=atexit_sleep_ms=0")
		return cmd
	}
	t.Cleanup(func() {
		_ = s.Stop()
		if _, err := os.Stat(lock + ".overlap"); !os.IsNotExist(err) {
			t.Error("overlapping children")
		}
	})
	return s, count
}

func waitStatus(t *testing.T, s *Supervisor, state string) Status {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if st := s.Status(); st.State == state {
			return st
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("expected %s, got %+v", state, s.Status())
	return Status{}
}

func TestRetryLimit(t *testing.T) {
	for _, mode := range []string{"missing", "invalid", "crash"} {
		t.Run(mode, func(t *testing.T) {
			s, n := fakeSupervisor(t, mode)
			s.Start(t.Context())
			st := waitStatus(t, s, "manual")
			if n.Load() != 5 || mode != "missing" && st.Generation != 5 {
				t.Fatalf("starts=%d status=%+v", n.Load(), st)
			}
			s.Start(t.Context())
			waitStatus(t, s, "manual")
			if n.Load() != 10 {
				t.Fatal(n.Load())
			}
		})
	}
}

func TestSharedProcess(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	s, n := fakeSupervisor(t, "ready")
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() { s.Start(t.Context()) })
	}
	wg.Wait()
	st := waitStatus(t, s, "ready")
	if !st.Authenticated || !st.RequiresAuth || len(st.Models) != 2 || st.Models[0].Efforts[0] != "high" {
		t.Fatal(st)
	}
	path := filepath.Join(t.TempDir(), "checkpoint")
	tr, err := s.Acquire("pending", func() error { return os.WriteFile(path, []byte("waiting_recovery"), 0600) })
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Acquire("done", func() error { t.Error("saved completed attempt"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.Complete(tr, "done")
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	s.Start(context.Background())
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "waiting_recovery" || n.Load() != 1 || s.Status().State != "stopped" {
		t.Fatalf("checkpoint=%s err=%v starts=%d", data, err, n.Load())
	}
	body, _ := json.Marshal(st)
	if strings.Contains(logs.String()+string(body), "secret-") || !strings.Contains(logs.String(), "REDACTED") {
		t.Fatal("unexpected account or stderr disclosure")
	}
}

func TestManualAfterSignOut(t *testing.T) {
	s, n := fakeSupervisor(t, "signed-out")
	for i := int32(1); i <= 2; i++ {
		s.Start(t.Context())
		st := waitStatus(t, s, "unavailable")
		if st.Authenticated || !st.RequiresAuth || n.Load() != i {
			t.Fatal(st)
		}
	}
}

func TestStopDuringBackoff(t *testing.T) {
	s, n := fakeSupervisor(t, "missing")
	s.delay = time.Hour
	s.Start(t.Context())
	waitStatus(t, s, "backoff")
	_ = s.Stop()
	if n.Load() != 1 {
		t.Fatal(n.Load())
	}
}

func TestCheckpointFailureStopsRestarts(t *testing.T) {
	s, n := fakeSupervisor(t, "ready")
	s.Start(t.Context())
	waitStatus(t, s, "ready")
	want := errors.New("checkpoint failed")
	tr, err := s.Acquire("pending", func() error { return want })
	if err != nil {
		t.Fatal(err)
	}
	tr.Close()
	waitStatus(t, s, "manual")
	s.Start(t.Context())
	if err := s.Stop(); !errors.Is(err, want) || n.Load() != 1 {
		t.Fatalf("error=%v starts=%d", err, n.Load())
	}
}
