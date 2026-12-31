package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

func TestProjectFilesAPI(t *testing.T) {
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	s := project.Service{Store: db}
	p, err := s.Create(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	handler := chi.NewRouter()
	RegisterWithProjects(handler, s, func(_ *http.Request, id uuid.UUID) bool { return id == p.ID })
	call := func(id uuid.UUID, method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/projects/"+id.String()+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	const path = "/file?path=graphs%2Freview%2Fprompts%2Fhello.md"
	const body = `{"content":"hello"}`
	call(uuid.New(), "POST", path, body, 403)
	call(p.ID, "GET", path, "", 404)
	call(p.ID, "POST", path, `{}`, 400)
	first := call(p.ID, "POST", path, body, 200)
	call(p.ID, "POST", path, body, 409)
	if got := call(p.ID, "GET", path, "", 200); got != first {
		t.Fatal(got)
	}
	if got := call(p.ID, "GET", "/files", "", 200); got != `[{"kind":"markdown","path":"graphs/review/prompts/hello.md"}]` {
		t.Fatal(got)
	}
	var file ProjectFile
	if err = json.Unmarshal([]byte(first), &file); err != nil || file.Content != "hello" || file.Version != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" {
		t.Fatal(first)
	}
	edit := fmt.Sprintf(`{"content":"","version":%q}`, file.Version)
	call(p.ID, "PUT", path, body, 400)
	call(p.ID, "PUT", path, `{"content":"","version":""}`, 400)
	call(p.ID, "POST", path, edit, 400)
	updated := call(p.ID, "PUT", path, edit, 200)
	call(p.ID, "PUT", path, edit, 409)
	if got := call(p.ID, "GET", path, "", 200); got != updated || got == first {
		t.Fatal(got)
	}
	call(p.ID, "GET", "/file?path=graphs%2F..%2Fproject.yaml", "", 400)
}
