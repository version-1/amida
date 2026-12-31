package api

import (
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/artifact"
	"github.com/version-1/amida/internal/store"
)

// Instance must resolve only the authenticated request context.
type ArtifactRoutes struct {
	Service  *artifact.Service
	Instance func(*http.Request) uuid.UUID
}

func (a ArtifactRoutes) scope(w http.ResponseWriter, r *http.Request) uuid.UUID {
	if a.Service != nil && a.Instance != nil {
		if id := a.Instance(r); id != uuid.Nil {
			return id
		}
	}
	writeJSON(w, 403, ApiError{Code: "forbidden", Message: "Instance access required"})
	return uuid.Nil
}

func metadata(a store.Artifact) Artifact {
	return Artifact{Id: a.ID, RunId: a.RunID, NodeRunId: a.NodeRunID, InputIds: a.Inputs, Name: a.Name, MediaType: a.MediaType, Size: a.Size}
}

func (a ArtifactRoutes) ListArtifacts(w http.ResponseWriter, r *http.Request) {
	instance := a.scope(w, r)
	if instance == uuid.Nil {
		return
	}
	list, err := a.Service.List(r.Context(), instance)
	if err != nil {
		writeJSON(w, 500, ApiError{Code: "storage", Message: "Cannot list artifacts"})
		return
	}
	result := make([]Artifact, len(list))
	for i, v := range list {
		result[i] = metadata(v)
	}
	writeJSON(w, 200, result)
}

func artifactMissing(w http.ResponseWriter) {
	writeJSON(w, 404, ApiError{Code: "not_found", Message: "Artifact not found"})
}

func (a ArtifactRoutes) GetArtifact(w http.ResponseWriter, r *http.Request, id ArtifactId) {
	instance := a.scope(w, r)
	if instance == uuid.Nil {
		return
	}
	item, err := a.Service.Get(r.Context(), instance, id)
	if err != nil {
		artifactMissing(w)
		return
	}
	writeJSON(w, 200, metadata(item))
}

func (a ArtifactRoutes) DownloadArtifact(w http.ResponseWriter, r *http.Request, id ArtifactId) {
	instance := a.scope(w, r)
	if instance == uuid.Nil {
		return
	}
	file, err := a.Service.Open(r.Context(), instance, id)
	if err != nil {
		artifactMissing(w)
		return
	}
	defer func() { _ = file.Close() }()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if _, err := io.Copy(w, file); err != nil {
		panic(http.ErrAbortHandler)
	}
}
