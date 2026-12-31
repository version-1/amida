package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/project"
)

type OwnsResource func(context.Context, uuid.UUID, string) bool

type server struct {
	*Access
	projects
	run OwnsResource
}

func Register(router chi.Router, access *Access, run OwnsResource, service project.Service) {
	allowed := func(r *http.Request, id uuid.UUID) bool {
		if id == uuid.Nil {
			return access.instance == uuid.Nil && chi.URLParam(r, "instanceId") == ""
		}
		return id == Instance(r)
	}
	HandlerWithOptions(server{access, projects{service, allowed}, run}, ChiServerOptions{
		Middlewares: []MiddlewareFunc{func(next http.Handler) http.Handler {
			protected := access.Protect(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch chi.RouteContext(r.Context()).RoutePattern() {
				case "/api/v1/health", "/api/v1/session":
					access.Local(next).ServeHTTP(w, r)
				case "/api/v1/projects", "/api/v1/projects/register":
					access.authenticated(next).ServeHTTP(w, r)
				default:
					protected.ServeHTTP(w, r)
				}
			})
		}},
		BaseRouter: router,
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusBadRequest, ApiError{Code: "invalid_parameter", Message: err.Error()})
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	body, err := json.Marshal(value)
	if err != nil {
		http.Error(w, "encoding error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (server) GetHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func unavailable(w http.ResponseWriter) {
	writeJSON(w, http.StatusNotImplemented, ApiError{Code: "not_implemented", Message: "Operation is not implemented"})
}

func (server) ListWorkflows(w http.ResponseWriter, _ *http.Request)          { unavailable(w) }
func (server) StartRun(w http.ResponseWriter, _ *http.Request, _ WorkflowId) { unavailable(w) }
func (s server) GetRun(w http.ResponseWriter, r *http.Request, id RunId) {
	if RequireResource(s.run, id, w, r) {
		unavailable(w)
	}
}
func (s server) CancelRun(w http.ResponseWriter, r *http.Request, id RunId) {
	if RequireResource(s.run, id, w, r) {
		unavailable(w)
	}
}
func (s server) StreamRunEvents(w http.ResponseWriter, r *http.Request, id RunId, _ StreamRunEventsParams) {
	if RequireResource(s.run, id, w, r) {
		unavailable(w)
	}
}
