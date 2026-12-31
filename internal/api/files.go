package api

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/project"
)

func fileError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, project.ErrFile):
		writeJSON(w, 400, ApiError{Code: "invalid_file", Message: "Invalid path or file content"})
	case errors.Is(err, project.ErrConflict), errors.Is(err, project.ErrChanged):
		writeJSON(w, 409, ApiError{Code: "conflict", Message: "Reopen the project file before saving"})
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, sql.ErrNoRows):
		writeJSON(w, 404, ApiError{Code: "not_found", Message: "Instance or file not found"})
	default:
		writeJSON(w, 500, ApiError{Code: "internal", Message: "File operation failed"})
	}
}

func (h projects) ListProjectFiles(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	if !h.allowed(w, r, id) {
		return
	}
	entries, err := h.service.ListFiles(r.Context(), id)
	if err != nil {
		fileError(w, err)
		return
	}
	out := make([]FileEntry, len(entries))
	for i, e := range entries {
		out[i] = FileEntry{Path: e.Path, Kind: FileEntryKind(e.Kind)}
	}
	writeJSON(w, 200, out)
}

func fileResult(w http.ResponseWriter, f project.File, err error) {
	if err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, 200, ProjectFile{Content: f.Content, Version: f.Version})
}

func (h projects) GetProjectFile(w http.ResponseWriter, r *http.Request, id uuid.UUID, p GetProjectFileParams) {
	if !h.allowed(w, r, id) {
		return
	}
	f, err := h.service.ReadFile(r.Context(), id, p.Path)
	fileResult(w, f, err)
}

func (h projects) CreateProjectFile(w http.ResponseWriter, r *http.Request, id uuid.UUID, p CreateProjectFileParams) {
	h.saveFile(w, r, id, p.Path, false)
}
func (h projects) UpdateProjectFile(w http.ResponseWriter, r *http.Request, id uuid.UUID, p UpdateProjectFileParams) {
	h.saveFile(w, r, id, p.Path, true)
}

func (h projects) saveFile(w http.ResponseWriter, r *http.Request, id uuid.UUID, name string, update bool) {
	if !h.allowed(w, r, id) {
		return
	}
	var body struct {
		Content *string         `json:"content"`
		Version json.RawMessage `json:"version"`
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 6*project.MaxFileBytes+1024))
	d.DisallowUnknownFields()
	if err != nil || media != "application/json" || d.Decode(&body) != nil || d.Decode(new(any)) != io.EOF || body.Content == nil || update != (body.Version != nil) {
		invalid(w)
		return
	}
	var base string
	if update {
		if json.Unmarshal(body.Version, &base) != nil || len(base) != 64 || strings.ToLower(base) != base {
			invalid(w)
			return
		}
		if _, err := hex.DecodeString(base); err != nil {
			invalid(w)
			return
		}
	}
	f, err := h.service.SaveFile(r.Context(), id, name, *body.Content, base)
	fileResult(w, f, err)
}
