package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/store"
)

func (s server) GetRecovery(w http.ResponseWriter, r *http.Request, id RunId, attempt string) {
	s.recovery(w, r, id, attempt, "")
}

func (s server) DecideRecovery(w http.ResponseWriter, r *http.Request, id RunId, attempt string) {
	var body DecideRecoveryJSONRequestBody
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&body) != nil || d.Decode(new(any)) != io.EOF {
		deny(w, 400)
		return
	}
	switch body.Decision {
	case "retry", "fail", "cancel":
		s.recovery(w, r, id, attempt, string(body.Decision))
	default:
		deny(w, 400)
	}
}

func (s server) recovery(w http.ResponseWriter, r *http.Request, id, attempt, choice string) {
	key, ok := s.key(w, r, id)
	if !ok {
		return
	}
	db := s.service.Store
	snap, err := db.ReadRun(r.Context(), key)
	if err != nil {
		fileError(w, err)
		return
	}
	for node := range snap.State.Waits {
		pending, err := engine.PendingRecovery(snap, node, attempt)
		if err != nil {
			continue
		}
		if choice == "" {
			writeJSON(w, 200, pending)
			return
		}
		result, err := engine.DecideRecovery(r.Context(), db, key, node, attempt, choice)
		if errors.Is(err, engine.ErrRecovery) || errors.Is(err, store.ErrStaleAttempt) {
			deny(w, 409)
			return
		}
		if err != nil {
			runError(w)
			return
		}
		writeJSON(w, 202, result)
		return
	}
	if choice == "" {
		deny(w, 404)
	} else {
		deny(w, 409)
	}
}
