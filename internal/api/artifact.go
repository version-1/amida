package api

import (
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/artifact"
	"github.com/version-1/amida/internal/store"
)

func (s server) artifactScope(w http.ResponseWriter, r *http.Request) (*artifact.Service, uuid.UUID) {
	id := Instance(r)
	if id == uuid.Nil {
		writeJSON(w, 403, ApiError{Code: "forbidden", Message: "Instance access required"})
		return nil, uuid.Nil
	}
	if !s.allowed(w, r, id) {
		return nil, uuid.Nil
	}
	return artifact.New(s.service.Store), id
}

func metadata(a store.Artifact) Artifact {
	return Artifact{Id: a.ID, RunId: a.RunID, NodeRunId: a.NodeRunID, InputIds: a.Inputs, Name: a.Name, MediaType: a.MediaType, Size: a.Size}
}

func (s server) ListArtifacts(w http.ResponseWriter, r *http.Request) {
	service, instance := s.artifactScope(w, r)
	if instance == uuid.Nil {
		return
	}
	list, err := service.List(r.Context(), instance)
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

func (s server) GetArtifact(w http.ResponseWriter, r *http.Request, id ArtifactId) {
	service, instance := s.artifactScope(w, r)
	if instance == uuid.Nil {
		return
	}
	item, err := service.Get(r.Context(), instance, id)
	if err != nil {
		artifactMissing(w)
		return
	}
	writeJSON(w, 200, metadata(item))
}

func (s server) DownloadArtifact(w http.ResponseWriter, r *http.Request, id ArtifactId) {
	service, instance := s.artifactScope(w, r)
	if instance == uuid.Nil {
		return
	}
	file, err := service.Open(r.Context(), instance, id)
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
