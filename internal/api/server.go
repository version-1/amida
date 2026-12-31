package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/project"
)

type OwnsResource func(context.Context, uuid.UUID, string) bool

type server struct {
	*Access
	projects
	run OwnsResource
	ctx context.Context
	app *codex.Supervisor
}

func Register(router chi.Router, access *Access, run OwnsResource, service project.Service) {
	RegisterWithCodex(router, access, run, service, nil, nil)
}

func RegisterWithCodex(router chi.Router, access *Access, run OwnsResource, service project.Service, ctx context.Context, app *codex.Supervisor) {
	allowed := func(r *http.Request, id uuid.UUID) bool {
		if id == uuid.Nil {
			return access.instance == uuid.Nil && chi.URLParam(r, "instanceId") == ""
		}
		return id == Instance(r)
	}
	HandlerWithOptions(server{access, projects{service, allowed}, run, ctx, app}, ChiServerOptions{
		Middlewares: []MiddlewareFunc{func(next http.Handler) http.Handler {
			protected := access.Protect(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch chi.RouteContext(r.Context()).RoutePattern() {
				case "/api/v1/health", "/api/v1/session":
					access.Local(next).ServeHTTP(w, r)
				case "/api/v1/codex", "/api/v1/codex/restart", "/api/v1/projects", "/api/v1/projects/register":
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

func (s server) GetCodexStatus(w http.ResponseWriter, _ *http.Request) {
	if s.app == nil {
		unavailable(w)
		return
	}
	st := s.app.Status()
	out := CodexStatus{State: CodexStatusState(st.State), Generation: int64(st.Generation),
		Authenticated: st.Authenticated, RequiresAuth: st.RequiresAuth, Models: make([]CodexModel, 0, len(st.Models))}
	for _, model := range st.Models {
		out.Models = append(out.Models, CodexModel{Id: model.ID, Efforts: model.Efforts})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s server) RestartCodex(w http.ResponseWriter, _ *http.Request) {
	if s.app == nil {
		unavailable(w)
		return
	}
	s.app.Start(s.ctx)
	w.WriteHeader(http.StatusAccepted)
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
