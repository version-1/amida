package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

type streamRecorder struct {
	*httptest.ResponseRecorder
	flushed func(string)
}

func (w streamRecorder) Flush() {
	w.ResponseRecorder.Flush()
	w.flushed(w.Body.String())
}

func TestRunReplay(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.Open(ctx, dir)
	check(err)
	inst, err := db.Register(ctx, uuid.Must(uuid.NewV7()), t.TempDir())
	check(err)
	key := store.RunKey{InstanceID: inst.ID, RunID: uuid.New()}
	state := store.RunState{Status: "running", Nodes: map[string]store.NodeState{"node": {Status: "running"}}}
	check(db.CreateRun(ctx, key, []byte("{}"), state, store.Event{Kind: "started"}))
	save := func(pos int64, a *store.Attempt, event store.Event) {
		t.Helper()
		check(db.UpdateRun(ctx, key, store.RunUpdate{ExpectedPosition: pos, State: state, Attempt: a, Event: event}))
	}
	for i := int64(1); i < 39; i++ {
		save(i, nil, store.Event{Kind: "tick"})
	}
	a := store.Attempt{ID: "one", NodeRunID: "node", Status: "running"}
	save(39, &a, store.Event{Kind: "attempt_started"})
	a.Status = "succeeded"
	state.Nodes["node"] = store.NodeState{Status: a.Status}
	save(40, &a, store.Event{Kind: "attempt_finished", Payload: []byte(`{"value":"private"}`)})
	// Stop immediately after commit, before any subscriber sees event 41.
	check(db.Close())
	db, err = store.Open(ctx, dir)
	check(err)
	defer func() { check(db.Close()) }()
	mask := new(project.Mask)
	mask.Add("private")
	service := project.Service{Store: db, Secrets: project.NewSecrets(dir, nil, mask)}
	path := "/api/v1/runs/" + key.RunID.String() + "/events"
	request := func(instance uuid.UUID, suffix, cursor, token string, flush func(string)) *httptest.ResponseRecorder {
		t.Helper()
		router := chi.NewRouter()
		Register(router, NewAccess("example.com", "test", instance), nil, service)
		sub, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		url := path
		if suffix != "" {
			url = "/api/v1/logs/" + key.RunID.String() + suffix
		}
		req := httptest.NewRequestWithContext(sub, "GET", url, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if cursor != "" {
			req.Header.Set("Last-Event-ID", cursor)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(streamRecorder{rec, func(body string) {
			if flush == nil {
				t.Fatal("unexpected stream")
			}
			flush(body)
			if strings.Contains(body, "id: 42\n") {
				cancel()
			}
		}}, req)
		return rec
	}
	large := strings.Repeat("abc", 50000)
	added := false
	replay := request(inst.ID, "", "40", "test", func(body string) {
		if !added && strings.Contains(body, "id: 41\n") {
			added = true
			save(41, nil, store.Event{Kind: "log", Payload: []byte(`{"text":"private` + large + `"}`)})
		}
	})
	body := replay.Body.String()
	if replay.Header().Get("Content-Type") != "text/event-stream" || !strings.HasPrefix(body, "id: 41\n") || strings.Count(body, "id: ") != 2 || !strings.Contains(body, "id: 42\n") || !strings.Contains(body, "[REDACTED]") || strings.Contains(body, "private") || len(body) > 1024 {
		t.Fatalf("bad replay %.400s", body)
	}
	next := request(inst.ID, "", "41", "test", func(string) {})
	if !strings.HasPrefix(next.Body.String(), "id: 42\n") || strings.Count(next.Body.String(), "id: ") != 1 {
		t.Fatal(next.Body)
	}
	snap, err := db.ReadRun(ctx, key)
	check(err)
	if snap.Position != 42 || len(snap.Attempts["node"]) != 1 || snap.Attempts["node"][0].ID != "one" {
		t.Fatal("replay repeated action")
	}
	log := request(inst.ID, "/42", "", "test", nil)
	var result struct{ Text string }
	check(json.Unmarshal(log.Body.Bytes(), &result))
	if log.Code != 200 || result.Text != "[REDACTED]"+large {
		t.Fatal("incorrect log")
	}
	save(42, nil, store.Event{Kind: "unsupported", Payload: []byte("[1]")})
	for _, tc := range []struct {
		instance              uuid.UUID
		suffix, cursor, token string
		status                int
	}{
		{inst.ID, "", "44", "test", 409}, {inst.ID, "", "-1", "test", 400},
		{inst.ID, "", "42", "test", 409},
		{inst.ID, "/41", "", "test", 404}, {inst.ID, "/42", "", "wrong", 401},
		{uuid.New(), "/42", "", "test", 404}, {uuid.New(), "", "40", "test", 404},
	} {
		if got := request(tc.instance, tc.suffix, tc.cursor, tc.token, nil); got.Code != tc.status {
			t.Fatalf("%+v: %d", tc, got.Code)
		}
	}
}
