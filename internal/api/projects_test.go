package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestProjects(t *testing.T) {
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	service := project.Service{Store: db}
	handler := chi.NewRouter()
	Register(handler, NewAccess("example.com", "test", uuid.Nil), nil, project.Service{})
	call := func(method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/projects"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer test")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	body := fmt.Sprintf(`{"path":%q}`, t.TempDir())
	call("POST", "", body, 403)
	handler = chi.NewRouter()
	Register(handler, NewAccess("example.com", "test", uuid.Nil), nil, service)
	registry := handler
	call("POST", "", body, 200)
	call("POST", "", body, 409)
	var p Profile
	if err = json.Unmarshal([]byte(call("POST", "/register", body, 200)), &p); err != nil {
		t.Fatal(err)
	}
	if p.InstanceId == uuid.Nil || p.Trusted {
		t.Fatal(p)
	}
	prefix := "/" + p.InstanceId.String()
	call("PUT", prefix+"/trust", `{"trusted":true}`, 403)
	second, err := service.Create(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	permitted := p.InstanceId
	handler = chi.NewRouter()
	Register(handler, NewAccess("example.com", "test", permitted), nil, service)
	other := "/" + second.ID.String()
	call("PUT", other+"/trust", `{"trusted":true}`, 403)
	call("POST", other+"/reopen", "", 403)
	call("PUT", other+"/settings", `{"model":"example","effort":"high"}`, 403)
	call("GET", "", "", 403)
	call("POST", prefix+"/reopen", "", 200)
	for _, bad := range []string{`{}`, `{"trusted":null}`, `{"trusted":true,"model":"x"}`, `{"trusted":true} {}`} {
		call("PUT", prefix+"/trust", bad, 400)
	}
	call("PUT", prefix+"/settings", `{"model":"example","effort":"extra"}`, 400)
	call("PUT", prefix+"/settings", `{"model":"example","effort":"medium"}`, 200)
	if _, err = service.ForExecution(t.Context(), permitted); err != project.ErrUntrusted {
		t.Fatal(err)
	}
	call("PUT", prefix+"/trust", `{"trusted":true}`, 200)
	got, err := service.ForExecution(t.Context(), permitted)
	if err != nil || got.Model != "example" || got.Effort != "medium" {
		t.Fatalf("%+v %v", got, err)
	}
	call("PUT", prefix+"/trust", `{"trusted":false}`, 200)
	handler = registry
	var list []Profile
	if err = json.Unmarshal([]byte(call("GET", "", "", 200)), &list); err != nil || len(list) != 2 || list[0].InstanceId != p.InstanceId || list[0].Trusted {
		t.Fatalf("%+v %v", list, err)
	}
	if list[1].InstanceId != second.ID || list[1].Trusted || list[1].Settings != (Settings{}) {
		t.Fatalf("unauthorized changes to second instance: %+v", list[1])
	}
}
