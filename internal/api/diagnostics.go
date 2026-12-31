package api

import (
	"database/sql"
	"errors"
	"net/http"
)

func (s server) ListRunAttempts(w http.ResponseWriter, r *http.Request, id RunId) {
	key, ok := s.key(w, r, id)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if _, err := s.service.Store.ReadRun(r.Context(), key); err != nil {
		fileError(w, err)
		return
	}
	list, err := s.service.Store.AttemptHistory(r.Context(), key)
	if err != nil {
		runError(w)
		return
	}
	writeJSON(w, 200, list)
}

func (s server) DownloadAttemptLog(w http.ResponseWriter, r *http.Request, id RunId, attempt string) {
	key, ok := s.key(w, r, id)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	err := s.service.Store.WriteAttemptLog(r.Context(), key, attempt, w)
	if errors.Is(err, sql.ErrNoRows) {
		deny(w, 404)
		return
	}
	if err != nil {
		panic(http.ErrAbortHandler)
	}
}
