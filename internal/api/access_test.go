package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/project"
)

func TestAccess(t *testing.T) {
	const host = "127.0.0.1:8000"
	const origin = "http://" + host
	const token = "Bearer test-token"
	selected, other := uuid.New(), uuid.New()
	access := NewAccess(host, "test-token", selected)
	router := chi.NewRouter()
	owners := map[string]uuid.UUID{"mine": selected, "foreign": other}
	owns := func(_ context.Context, scope uuid.UUID, id string) bool { return owners[id] == scope }
	Register(router, access, owns, project.Service{})
	var saved []string
	resource := access.Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if !RequireResource(owns, id, w, r) {
			return
		}
		if r.Method == "POST" {
			saved = append(saved, id)
		}
		w.WriteHeader(204)
	}))
	router.Method("GET", "/api/v1/files/{id}", resource)
	router.Method("POST", "/api/v1/approvals/{id}", resource)
	request := func(method, path string) *http.Request {
		r := httptest.NewRequest(method, origin+"/api/v1/"+path, nil)
		r.Header.Set("Origin", origin)
		return r
	}
	check := func(r *http.Request, status int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		if rec.Code != status {
			t.Fatalf("%s %s: got %d, want %d", r.Method, r.URL, rec.Code, status)
		}
		return rec
	}
	login := request("POST", "session")
	check(login, 401)
	login.Header.Set("Authorization", token)
	login.Header.Del("Origin")
	check(login, 403)
	login.Header.Set("Origin", origin)
	res := check(login, 200)
	var session struct {
		CSRF string `json:"csrfToken"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &session); err != nil || session.CSRF == "" {
		t.Fatal("missing CSRF token")
	}
	cookies := res.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/api/v1/" || cookies[0].MaxAge <= 0 {
		t.Fatal("unsafe session cookie")
	}
	browser := func(method, path string) *http.Request {
		r := request(method, path)
		r.AddCookie(cookies[0])
		if method == "POST" {
			r.Header.Set("X-CSRF-Token", session.CSRF)
		}
		return r
	}
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "runs/mine", 501}, {"GET", "runs/mine/events", 501}, {"GET", "files/mine", 204},
		{"GET", "runs/foreign", 404}, {"GET", "runs/foreign/events", 404}, {"POST", "runs/foreign/cancel", 404},
		{"GET", "files/foreign", 404}, {"POST", "approvals/foreign", 404},
	} {
		check(request(tc.method, tc.path), 401)
		check(browser(tc.method, tc.path), tc.status)
	}
	reconnect := browser("GET", "runs/mine/events")
	reconnect.Header.Set("Last-Event-ID", "42")
	check(reconnect, 501)
	reconnect.Header.Set("Origin", "null")
	check(reconnect, 403)
	reconnect.Header.Set("Origin", origin)
	reconnect.Host = "evil.example"
	check(reconnect, 403)
	for name, change := range map[string]func(*http.Request){
		"missing csrf":     func(r *http.Request) { r.Header.Del("X-CSRF-Token") },
		"wrong csrf":       func(r *http.Request) { r.Header.Set("X-CSRF-Token", "wrong") },
		"duplicate csrf":   func(r *http.Request) { r.Header.Add("X-CSRF-Token", "wrong") },
		"no origin":        func(r *http.Request) { r.Header.Del("Origin") },
		"different port":   func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:8001") },
		"duplicate origin": func(r *http.Request) { r.Header.Add("Origin", origin) },
		"host":             func(r *http.Request) { r.Host = "localhost:8000" },
	} {
		t.Run(name, func(t *testing.T) {
			r := browser("POST", "approvals/mine")
			change(r)
			check(r, 403)
		})
	}
	if len(saved) != 0 {
		t.Fatal("unauthorized write")
	}
	check(browser("POST", "approvals/mine"), 204)
	cli := request("POST", "approvals/mine")
	cli.Header.Del("Origin")
	cli.Header.Set("Authorization", token)
	check(cli, 204)
	cli.Header.Set("Authorization", "Bearer wrong")
	check(cli, 401)
	if len(saved) != 2 {
		t.Fatal("unexpected writes")
	}
	access.sessions[cookies[0].Value] = sessionExpired()
	check(browser("GET", "files/mine"), 401)
}

func sessionExpired() session { return session{expires: time.Now().Add(-time.Minute)} }
