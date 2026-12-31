package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/api"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestHumanCommands(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	db, err := store.Open(ctx, t.TempDir())
	check(err)
	defer db.Close()
	inst, err := db.Register(ctx, uuid.Must(uuid.NewV7()), t.TempDir())
	check(err)
	key := store.RunKey{InstanceID: inst.ID, RunID: uuid.Must(uuid.NewV7())}
	state, err := engine.InitialState(engine.StartGraph("graph", "ask", nil))
	check(err)
	check(db.CreateRun(ctx, key, []byte("{}"), state, store.Event{Kind: "created"}))
	s := engine.Scheduler{Store: db, Key: key, Slots: 1, Inbox: engine.NewHumanInbox(),
		Graph:   engine.Graph{Nodes: map[string]engine.Node{"ask": {Human: &action.Human{Prompt: "Publish?"}}}},
		Execute: func(context.Context, engine.Dispatch) engine.Response { panic("unexpected worker") }}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, nil); close(done) }()
	defer func() { cancel(); <-done }()
	router := chi.NewRouter()
	server := httptest.NewUnstartedServer(router)
	access := api.NewAccess(server.Listener.Addr().String(), "test", inst.ID)
	access.Human = func(instanceID, runID uuid.UUID) *engine.Scheduler { return &s }
	api.Register(router, access, nil, project.Service{Store: db})
	server.Start()
	defer server.Close()
	client := Client{Port: uint16(server.Listener.Addr().(*net.TCPAddr).Port), Token: "test"}
	run := func(args ...string) (string, error) {
		cmd := NewHumanCommand(client)
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(ctx)
		return out.String(), err
	}
	id := key.RunID.String()
	var list []api.HumanRequest
	for len(list) == 0 {
		out, err := run("list", id)
		check(err)
		check(json.Unmarshal([]byte(out), &list))
	}
	if len(list) != 1 || list[0].Prompt != "Publish?" {
		t.Fatal(list)
	}
	rid := list[0].RequestId.String()
	url := "/api/v1/runs/" + id + "/human-requests/" + rid
	for _, body := range []string{`{}`, `{"approved":null}`, `{"approved":"false"}`, `{"approved":true,"approved":false}`, `{"approved":false,"x":0}`, `{"approved":true}{}`} {
		resp, err := client.Do(ctx, http.MethodPost, url, strings.NewReader(body))
		check(err)
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Fatalf("%s: %d", body, resp.StatusCode)
		}
	}
	resp, err := http.Post(server.URL+url, "application/json", strings.NewReader(`{"approved":true}`))
	check(err)
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatal(resp.StatusCode)
	}
	_, err = run("reject", id, rid)
	check(err)
	check(<-done)
	if _, err = run("approve", id, rid); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatal(err)
	}
	snap, err := db.ReadRun(ctx, key)
	check(err)
	var g engine.GraphRun
	check(json.Unmarshal(snap.State.Data, &g))
	if g.Outcome() != engine.Succeeded || g.State.Successes[0].Output.(map[string]any)["approved"] != false {
		t.Fatal(g)
	}
}
