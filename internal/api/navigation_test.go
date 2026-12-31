package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestNavigation(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	router := chi.NewRouter()
	var denied uuid.UUID
	RegisterWithProjects(router, project.Service{Store: db}, func(_ *http.Request, id uuid.UUID) bool { return id != denied })
	project := uuid.Must(uuid.NewV7())
	register := func() uuid.UUID {
		instance, err := db.Register(ctx, project, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return instance.ID
	}
	a, b := register(), register()
	event := store.Event{Kind: "created"}
	create := func(instance uuid.UUID, state store.RunState) store.RunKey {
		if state.Status == "running" {
			state.Data = json.RawMessage(`{"Successes":[{"Artifacts":{"summary":{"artifact_id":"doc-1"}}}]}`)
		}
		key := store.RunKey{InstanceID: instance, RunID: uuid.New()}
		def := json.RawMessage(`{"name":"Report","root":{"nodes":[{"id":"build","artifacts":[{"name":"summary","path":"private"}]}]}}`)
		if err := db.CreateRun(ctx, key, def, state, event); err != nil {
			t.Fatal(err)
		}
		return key
	}
	pending := create(a, store.RunState{Status: "running", Waits: map[string]store.WaitState{"w": {Kind: "approval"}, "other": {Kind: "timer"}}})
	failed := create(a, store.RunState{Status: "failed"})
	create(b, store.RunState{Status: "failed"})
	get := func(path string, dst any) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/navigation/"+path, nil))
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), dst) != nil {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	denied = b
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/navigation/"+b.String(), nil))
	if rec.Code != 403 {
		t.Fatal(rec.Code)
	}
	denied = uuid.Nil
	check := func(instance uuid.UUID, query string, count int) []NavigationTarget {
		t.Helper()
		var items []NavigationTarget
		get(instance.String()+query, &items)
		if len(items) != count {
			t.Fatalf("%s: %+v", query, items)
		}
		return items
	}
	check(a, "?q=missing", 0)
	check(a, "?q=private", 0)
	check(a, "?q=REPORT", 4)
	check(b, "?q=report", 2)
	check(a, "?q=root", 2)
	check(b, "?q=summary", 0)
	check(a, "?q=doc-1", 1)
	hits := check(a, "?q=summary", 1)
	if hits[0].Id != "doc-1" || hits[0].Kind != NavigationTargetKindArtifact {
		t.Fatal(hits)
	}
	for range 2 {
		for _, item := range check(a, "", 2) {
			switch item.Id {
			case pending.RunID.String():
				if *item.Notice != Approval || *item.ApprovalId != "w" {
					t.Fatal(item)
				}
			case failed.RunID.String():
				if *item.Notice != Failed {
					t.Fatal(item)
				}
			default:
				t.Fatal(item)
			}
		}
	}
	for _, key := range []store.RunKey{pending, failed} {
		if err := db.UpdateRun(ctx, key, store.RunUpdate{ExpectedPosition: 1, State: store.RunState{Status: "done"}, Event: store.Event{Kind: "resolved"}}); err != nil {
			t.Fatal(err)
		}
	}
	check(a, "", 0)
	check(b, "", 1)
}
