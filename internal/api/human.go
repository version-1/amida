package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/workflow"
)

// HumanAccess resolves a scheduler within the authenticated Instance.
type HumanAccess func(instanceID, runID uuid.UUID) *engine.Scheduler

func (s server) humanRun(w http.ResponseWriter, r *http.Request, id RunId) *engine.Scheduler {
	if s.run != nil && !RequireResource(s.run, id, w, r) {
		return nil
	}
	instance := Instance(r)
	runID, err := uuid.Parse(id)
	if err == nil && instance != uuid.Nil && s.Human != nil {
		if run := s.Human(instance, runID); run != nil && run.Key.InstanceID == instance && run.Key.RunID == runID {
			return run
		}
	}
	deny(w, http.StatusNotFound)
	return nil
}

func (s server) ListHumanRequests(w http.ResponseWriter, r *http.Request, id RunId) {
	run := s.humanRun(w, r, id)
	if run == nil {
		return
	}
	items, err := run.HumanRequests(r.Context())
	if err != nil {
		humanError(w, err)
		return
	}
	list := make([]HumanRequest, 0, len(items))
	for _, item := range items {
		list = append(list, HumanRequest{RequestId: item.ID, NodeId: item.NodeID, Prompt: item.Prompt, Deadline: item.Deadline})
	}
	writeJSON(w, http.StatusOK, list)
}

// Read exactly one boolean field. Struct decoding would also accept
// duplicate keys, case variants and null.
func approval(body io.Reader) (bool, error) {
	d := json.NewDecoder(body)
	for _, want := range []any{json.Delim('{'), "approved"} {
		if tok, err := d.Token(); err != nil || tok != want {
			return false, workflow.ErrInvalid
		}
	}
	tok, err := d.Token()
	approved, ok := tok.(bool)
	if err != nil || !ok {
		return false, workflow.ErrInvalid
	}
	if tok, err = d.Token(); err != nil || tok != json.Delim('}') {
		return false, workflow.ErrInvalid
	}
	if _, err = d.Token(); err != io.EOF {
		return false, workflow.ErrInvalid
	}
	return approved, nil
}

func (s server) RespondHuman(w http.ResponseWriter, r *http.Request, id RunId, requestID uuid.UUID) {
	run := s.humanRun(w, r, id)
	if run == nil {
		return
	}
	approved, err := approval(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		humanError(w, err)
		return
	}
	if run.Inbox == nil {
		humanError(w, engine.ErrNotPending)
		return
	}
	if err = run.Inbox.Respond(r.Context(), requestID, approved); err != nil {
		humanError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func humanError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workflow.ErrInvalid):
		writeJSON(w, 400, ApiError{Code: "invalid_response", Message: "Invalid response"})
	case errors.Is(err, engine.ErrNotPending):
		writeJSON(w, 409, ApiError{Code: "not_pending", Message: "Request is not pending"})
	default:
		writeJSON(w, 500, ApiError{Code: "internal", Message: "Human request failed"})
	}
}
