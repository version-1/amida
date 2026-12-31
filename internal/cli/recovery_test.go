package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/version-1/amida/internal/api"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestRecoveryCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.Open(ctx, t.TempDir())
	check(err)
	defer func() { check(db.Close()) }()
	service := project.Service{Store: db}
	inst, err := service.Create(ctx, t.TempDir())
	check(err)
	key := store.RunKey{InstanceID: inst.ID, RunID: uuid.New()}
	state, err := engine.InitialState(engine.StartGraph("graph", "start", nil))
	check(err)
	check(db.CreateRun(ctx, key, json.RawMessage("{}"), state, store.Event{Kind: "created"}))
	router := chi.NewRouter()
	server := httptest.NewUnstartedServer(router)
	api.Register(router, api.NewAccess(server.Listener.Addr().String(), "token", inst.ID), nil, service)
	server.Start()
	defer server.Close()
	port := uint16(server.Listener.Addr().(*net.TCPAddr).Port)
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".amida", "run")
	check(os.MkdirAll(dir, 0700))
	check(os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d-test.token", port)), []byte("token"), 0600))
	started := make(chan engine.Dispatch, 2)
	scheduler := engine.Scheduler{Store: db, Key: key, Slots: 1, Root: t.TempDir(), Graph: engine.Graph{Nodes: map[string]engine.Node{"start": {}}}}
	scheduler.Execute = func(_ context.Context, d engine.Dispatch) engine.Response {
		started <- d
		if d.Resume != nil {
			return engine.Response{}
		}
		wait, _ := (engine.Recovery{AttemptID: d.ID, ThreadID: "thread", TurnID: "turn", Stopped: true, Diff: "changed", History: []string{"completed"}}).Wait()
		return engine.Response{Wait: wait}
	}
	done := make(chan error, 1)
	go func() { done <- scheduler.Run(ctx, nil) }()
	var first engine.Dispatch
	select {
	case first = <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for {
		snap, err := db.ReadRun(ctx, key)
		check(err)
		if len(snap.State.Waits) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	check(db.SaveSession(ctx, store.Session{InstanceID: inst.ID.String(), SessionKey: "key", ThreadID: "thread"}))
	check(db.ReserveTurn(ctx, store.TurnReservation{AttemptID: first.ID, ThreadID: "thread", Generation: 1}))
	check(db.BeginHistory(ctx, key, "graph", first.Work.Run.ID, first.ID))
	check(db.AppendMaskedLine(ctx, first.ID, json.RawMessage(`{"data":"[REDACTED]"}`)))
	var out bytes.Buffer
	invoke := func(args ...string) error {
		cmd := &cobra.Command{SilenceUsage: true, SilenceErrors: true}
		AddCommands(cmd, &port)
		cmd.SetOut(&out)
		cmd.SetArgs(append(args, "--instance", inst.ID.String()))
		return cmd.ExecuteContext(ctx)
	}
	check(invoke("run", "recovery", key.RunID.String(), first.ID))
	check(invoke("run", "recover", key.RunID.String(), first.ID, "retry"))
	if err := invoke("run", "recover", key.RunID.String(), first.ID, "fail"); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		check(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case next := <-started:
		if next.Resume == nil || next.ID == first.ID || next.Workspace != first.Workspace {
			t.Fatal(next)
		}
	default:
		t.Fatal("missing retry")
	}
	for _, field := range []string{"changed", "completed", "[REDACTED]", "retry", "impact"} {
		if !strings.Contains(out.String(), field) {
			t.Fatal(out.String())
		}
	}
}
