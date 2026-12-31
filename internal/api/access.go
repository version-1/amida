package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Access binds both credentials to the Instance selected at daemon startup.
type Access struct {
	Human       HumanAccess
	host, token string
	instance    uuid.UUID
	mu          sync.Mutex
	sessions    map[string]session
}

type session struct {
	csrf    string
	expires time.Time
}

func NewAccess(host, token string, instance uuid.UUID) *Access {
	return &Access{host: host, token: token, instance: instance, sessions: make(map[string]session)}
}

func deny(w http.ResponseWriter, status int) {
	writeJSON(w, status, ApiError{Code: "access_denied", Message: http.StatusText(status)})
}

func (a *Access) Local(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origins := r.Header.Values("Origin")
		if a.host == "" || r.Host != a.host || len(origins) > 1 || (len(origins) == 1 && origins[0] != "http://"+a.host) {
			deny(w, 403)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func matches(h http.Header, key, value string) bool {
	vs := h.Values(key)
	return len(vs) == 1 && subtle.ConstantTimeCompare([]byte(vs[0]), []byte(value)) == 1
}

func (a *Access) bearer(r *http.Request) bool {
	return a.token != "" && matches(r.Header, "Authorization", "Bearer "+a.token)
}

const cookieName = "amida_session"
const lifetime = 8 * time.Hour

func (a *Access) CreateSession(w http.ResponseWriter, r *http.Request) {
	if !a.bearer(r) {
		deny(w, 401)
		return
	}
	if !matches(r.Header, "Origin", "http://"+a.host) {
		deny(w, 403)
		return
	}
	key := rand.Text()
	s := session{csrf: rand.Text(), expires: time.Now().Add(lifetime)}
	a.mu.Lock()
	for id, old := range a.sessions {
		if !time.Now().Before(old.expires) {
			delete(a.sessions, id)
		}
	}
	a.sessions[key] = s
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: key, Path: "/api/v1/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(lifetime.Seconds()), Secure: r.TLS != nil})
	writeJSON(w, 200, map[string]string{"csrfToken": s.csrf})
}

func (a *Access) authenticate(r *http.Request) int {
	if len(r.Header.Values("Authorization")) > 0 {
		if a.bearer(r) {
			return 0
		}
		return 401
	}
	cookies := r.CookiesNamed(cookieName)
	if len(cookies) != 1 {
		return 401
	}
	a.mu.Lock()
	s, ok := a.sessions[cookies[0].Value]
	a.mu.Unlock()
	if !ok || !time.Now().Before(s.expires) {
		return 401
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead &&
		(!matches(r.Header, "Origin", "http://"+a.host) || !matches(r.Header, "X-CSRF-Token", s.csrf)) {
		return 403
	}
	return 0
}

type instanceKey struct{}

// Instance returns the authenticated scope, never a client-supplied identifier.
func Instance(r *http.Request) uuid.UUID {
	id, _ := r.Context().Value(instanceKey{}).(uuid.UUID)
	return id
}

// Protect applies to REST, streams, artifact downloads and approval responses.
// Resource handlers must resolve IDs within Instance(r).
func (a *Access) Protect(next http.Handler) http.Handler {
	return a.authenticated(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.instance == uuid.Nil {
			deny(w, 403)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), instanceKey{}, a.instance)))
	}))
}

func (a *Access) authenticated(next http.Handler) http.Handler {
	return a.Local(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status := a.authenticate(r); status != 0 {
			deny(w, status)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// RequireResource fails closed before dispatch, including before opening a stream.
func RequireResource(owns func(context.Context, uuid.UUID, string) bool, id string, w http.ResponseWriter, r *http.Request) bool {
	instance := Instance(r)
	if instance == uuid.Nil || owns == nil || !owns(r.Context(), instance, id) {
		deny(w, 404)
		return false
	}
	return true
}
