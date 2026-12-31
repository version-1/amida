package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestAttemptAccess(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	check(t, err)
	defer func() { _ = db.Close() }()
	_, a := setupArtifact(t, db, t.TempDir())
	_, b := setupArtifact(t, db, t.TempDir())
	check(t, db.SaveSession(ctx, store.Session{InstanceID: a.InstanceID.String(), SessionKey: "s", ThreadID: "thread"}))
	check(t, db.ReserveTurn(ctx, store.TurnReservation{AttemptID: "try", ThreadID: "thread", Generation: 1, Model: "m", Effort: "low"}))
	if db.BeginHistory(ctx, b.RunKey, "graph", "node", "try") == nil {
		t.Fatal("foreign session")
	}
	check(t, db.BeginHistory(ctx, a.RunKey, "graph", "node", "try"))
	check(t, db.AppendMaskedLine(ctx, "try", json.RawMessage(`{"text":"safe"}`)))
	get := func(instance uuid.UUID, path, token string, status int) string {
		t.Helper()
		router := chi.NewRouter()
		Register(router, NewAccess("example.com", "test", instance), nil, project.Service{Store: db})
		req := httptest.NewRequest("GET", "/api/v1/runs/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != status || status != 200 && strings.Contains(rr.Body.String(), "safe") {
			t.Fatal(rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	path := a.RunID.String() + "/history/attempts"
	for _, p := range []string{path, path + "/try/log"} {
		get(a.InstanceID, p, "bad", 401)
		get(b.InstanceID, p, "test", 404)
	}
	get(b.InstanceID, b.RunID.String()+"/history/attempts/try/log", "test", 404)
	get(a.InstanceID, path+"/missing/log", "test", 404)
	if got := get(a.InstanceID, path+"/try/log", "test", 200); got != "{\"text\":\"safe\"}\n" {
		t.Fatal(got)
	}
	history := get(a.InstanceID, path, "test", 200)
	var rows []AttemptHistory
	check(t, json.Unmarshal([]byte(history), &rows))
	if len(rows) != 1 || rows[0].AttemptId != "try" || !strings.Contains(history, `"inputTokens":null`) || strings.Contains(history, "safe") {
		t.Fatal(history)
	}
}
