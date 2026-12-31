package daemon

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/api"
	"github.com/version-1/amida/internal/project"
)

type testKeys struct{ err error }

func (k *testKeys) Set(_, _, _ string) error        { return k.err }
func (k *testKeys) Delete(_, _ string) error        { return k.err }
func (k *testKeys) Get(_, _ string) (string, error) { panic("management must not resolve secrets") }

func TestSecrets(t *testing.T) {
	const value = "do-not-emit"
	keys := new(testKeys)
	mask := new(project.Mask)
	config := Config{Projects: project.Service{Secrets: project.NewSecrets(t.TempDir(), keys, mask)}}
	id := uuid.New()
	call := func(instance uuid.UUID, method, path, token string, status int) string {
		t.Helper()
		h := handler(t.Context(), nil, fstest.MapFS{}, api.NewAccess("example.com", "test", instance), config)
		req := httptest.NewRequest(method, "/api/v1/secrets"+path, strings.NewReader(`{"value":"do-not-emit"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status || strings.Contains(rec.Body.String(), value) {
			t.Fatalf("unsafe or unexpected response %d", rec.Code)
		}
		return rec.Body.String()
	}
	call(uuid.Nil, "PUT", "/KEY", "test", 403)
	call(id, "PUT", "/KEY", "wrong", 401)
	call(id, "PUT", "/bad.name", "test", 400)
	call(id, "PUT", "/KEY", "test", 204)
	if call(id, "GET", "", "test", 200) != `["KEY"]` || call(uuid.New(), "GET", "", "test", 200) != "[]" {
		t.Fatal("incorrect scope")
	}
	keys.err = errors.New(value)
	call(id, "PUT", "/KEY", "test", 503)
	call(id, "DELETE", "/KEY", "test", 503)
	keys.err = nil
	call(id, "DELETE", "/KEY", "test", 204)
	if call(id, "GET", "", "test", 200) != "[]" {
		t.Fatal("not revoked")
	}
	rec := httptest.NewRecorder()
	mask.Add("5")
	mask.Add("event")
	err := api.WriteRunEvent(rec, mask, api.RunEvent{EventId: 5, Payload: map[string]any{"items": []string{"prefix " + value}}})
	frame := rec.Body.String()
	if !strings.Contains(frame, `"eventId":5`) {
		t.Fatal("corrupt event envelope")
	}
	if err != nil || strings.Contains(frame, value) || !strings.Contains(frame, "[REDACTED]") || !strings.HasPrefix(frame, "id: 5\ndata: ") || !strings.HasSuffix(frame, "\n\n") {
		t.Fatal("unsafe SSE")
	}
}
