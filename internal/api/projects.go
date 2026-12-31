package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"

	"github.com/google/uuid"
	wire "github.com/version-1/amida/internal/api/projectapi"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

// ProjectAccess must authenticate requests and check mutation protections.
// The nil UUID requires registry-wide access (including all local paths).
type ProjectAccess func(*http.Request, uuid.UUID) bool

type projects struct {
	service project.Service
	access  ProjectAccess
}

func Projects(service project.Service, access ProjectAccess) http.Handler {
	return wire.HandlerWithOptions(projects{service, access}, wire.ChiServerOptions{
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, _ error) { invalid(w) },
	})
}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func invalid(w http.ResponseWriter) {
	respond(w, 400, wire.Error{Code: "invalid_request", Message: "Invalid project request"})
}

func (h projects) allowed(w http.ResponseWriter, r *http.Request, id uuid.UUID) bool {
	if h.access == nil || !h.access(r, id) {
		respond(w, 403, wire.Error{Code: "forbidden", Message: "Access denied"})
		return false
	}
	return true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	d.DisallowUnknownFields()
	if err != nil || media != "application/json" || d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		invalid(w)
		return false
	}
	return true
}

func output(p store.Profile) wire.Profile {
	return wire.Profile{InstanceId: p.ID, ProjectId: p.ProjectID, Path: p.Path, Trusted: p.Trusted, Settings: wire.Settings{Model: p.Model, Effort: wire.SettingsEffort(p.Effort)}}
}

func result(w http.ResponseWriter, p store.Profile, err error) {
	switch {
	case err == nil:
		respond(w, 200, output(p))
	case errors.Is(err, sql.ErrNoRows):
		respond(w, 404, wire.Error{Code: "not_found", Message: "Unknown instance"})
	case errors.Is(err, project.ErrManifest), errors.Is(err, project.ErrSettings):
		invalid(w)
	case errors.Is(err, project.ErrChanged), errors.Is(err, os.ErrExist):
		respond(w, 409, wire.Error{Code: "conflict", Message: "Project identity conflict"})
	default:
		respond(w, 500, wire.Error{Code: "internal", Message: "Project operation failed"})
	}
}

func (h projects) RecentProjects(w http.ResponseWriter, r *http.Request) {
	if !h.allowed(w, r, uuid.Nil) {
		return
	}
	list, err := h.service.Store.Recent(r.Context())
	if err != nil {
		result(w, store.Profile{}, err)
		return
	}
	out := make([]wire.Profile, len(list))
	for i, p := range list {
		out[i] = output(p)
	}
	respond(w, 200, out)
}

func (h projects) CreateProject(w http.ResponseWriter, r *http.Request) {
	var d wire.Directory
	if !h.allowed(w, r, uuid.Nil) || !decode(w, r, &d) {
		return
	}
	p, err := h.service.Create(r.Context(), d.Path)
	result(w, p, err)
}

func (h projects) RegisterProject(w http.ResponseWriter, r *http.Request) {
	var d wire.Directory
	if !h.allowed(w, r, uuid.Nil) || !decode(w, r, &d) {
		return
	}
	p, err := h.service.Register(r.Context(), d.Path)
	result(w, p, err)
}

func (h projects) ReopenProject(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	if !h.allowed(w, r, id) {
		return
	}
	p, err := h.service.Reopen(r.Context(), id)
	result(w, p, err)
}

func (h projects) UpdateTrust(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var body struct {
		Trusted *bool `json:"trusted"`
	}
	if !h.allowed(w, r, id) || !decode(w, r, &body) {
		return
	}
	if body.Trusted == nil {
		invalid(w)
		return
	}
	p, err := h.service.Trust(r.Context(), id, *body.Trusted)
	result(w, p, err)
}

func (h projects) UpdateSettings(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var body struct {
		Model  *string `json:"model"`
		Effort *string `json:"effort"`
	}
	if !h.allowed(w, r, id) || !decode(w, r, &body) {
		return
	}
	if body.Model == nil || body.Effort == nil {
		invalid(w)
		return
	}
	p, err := h.service.Settings(r.Context(), id, *body.Model, *body.Effort)
	result(w, p, err)
}
