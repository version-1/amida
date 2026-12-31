package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestRecoveryChild(t *testing.T) {
	status := os.Getenv("AMIDA_RECOVERY_CHILD")
	if status == "" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var req message
		if json.Unmarshal(scanner.Bytes(), &req) != nil {
			os.Exit(2)
		}
		var result string
		switch req.Method {
		case "initialize":
			result = `{"userAgent":"fake"}`
		case "initialized":
			continue
		case "account/read":
			result = `{"account":{"type":"chatgpt"},"requiresOpenaiAuth":true}`
		case "model/list":
			result = `{"data":[{"model":"one","supportedReasoningEfforts":[{"reasoningEffort":"high"}]}]}`
		case "thread/start":
			result = `{"thread":{"id":"thread"},"model":"one","reasoningEffort":"high"}`
		case "turn/start":
			fmt.Printf(`{"id":%s,"result":{"turn":{"id":"turn","status":"inProgress"}}}`+"\n", req.ID)
			os.Exit(3)
		case "thread/resume":
			result = fmt.Sprintf(`{"thread":{"id":"thread","turns":[{"id":"turn","status":%q,"items":[{"type":"agentMessage","text":"{}"}]}]}}`, status)
		default:
			os.Exit(4)
		}
		fmt.Printf(`{"id":%s,"result":%s}`+"\n", req.ID, result)
	}
	os.Exit(0)
}

func TestChildStopsDuringTurn(t *testing.T) {
	for _, status := range []string{"completed", "inProgress", "unknown"} {
		t.Run(status, func(t *testing.T) {
			s := NewSupervisor()
			s.delay = time.Millisecond
			s.command = func() *exec.Cmd {
				cmd := exec.Command(os.Args[0], "-test.run=^TestRecoveryChild$")
				cmd.Env = append(os.Environ(), "AMIDA_RECOVERY_CHILD="+status, "GORACE=atexit_sleep_ms=0")
				return cmd
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			s.Start(ctx)
			defer func() {
				if err := s.Stop(); err != nil {
					t.Error(err)
				}
			}()
			waitStatus(t, s, "ready")
			checkpoint := make(chan struct{})
			db, err := store.Open(ctx, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			inst, err := (project.Service{Store: db}).Create(ctx, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Trust(ctx, inst.ID, true); err != nil {
				t.Fatal(err)
			}
			key := store.SessionKey{InstanceID: inst.ID.String(), SessionKey: "session"}
			first, err := s.StartTurn(ctx, db, key, TurnRequest{AttemptID: "attempt", Cwd: t.TempDir(), Input: []json.RawMessage{json.RawMessage(`{"type":"text","text":"input"}`)}}, func() error { close(checkpoint); return nil })
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-checkpoint:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			waitStatus(t, s, "ready")
			next, obs, err := s.Reattach(ctx, db, first, store.Approval{InstanceID: inst.ID, AttemptID: "attempt"})
			if err == nil && (next == nil || next.Transport == first.Transport) {
				t.Fatal("no replacement transport")
			}
			if status == "unknown" {
				if !errors.Is(err, ErrUnknownTurn) || obs.Stopped {
					t.Fatal(obs, err)
				}
			} else if err != nil || obs.Running != (status == "inProgress") || (obs.Completion != nil) != (status == "completed") {
				t.Fatal(obs, err)
			}
		})
	}
}
