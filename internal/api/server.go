package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/version-1/amida/internal/project"
)

type server struct {
	projects
	ArtifactRoutes
}

func Register(router chi.Router) {
	register(router, server{})
}

func RegisterWithArtifacts(router chi.Router, artifacts ArtifactRoutes) {
	register(router, server{ArtifactRoutes: artifacts})
}

func RegisterWithProjects(router chi.Router, service project.Service, access ProjectAccess) {
	register(router, server{projects: projects{service, access}})
}

func register(router chi.Router, s server) {
	HandlerWithOptions(s, ChiServerOptions{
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
func (server) GetRun(w http.ResponseWriter, _ *http.Request, _ RunId)        { unavailable(w) }
func (server) CancelRun(w http.ResponseWriter, _ *http.Request, _ RunId)     { unavailable(w) }
func (server) StreamRunEvents(w http.ResponseWriter, _ *http.Request, _ RunId, _ StreamRunEventsParams) {
	unavailable(w)
}
