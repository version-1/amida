package api

import (
	json "encoding/json/v2"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/workflow"
)

func (s server) humanRun(w http.ResponseWriter, r *http.Request, id RunId) *engine.Scheduler {
	key, ok := s.key(w, r, id)
	if !ok {
		return nil
	}
	s.runs.mu.Lock()
	job := s.active[key]
	s.runs.mu.Unlock()
	if job != nil {
		return job.scheduler
	}
	if _, err := s.service.Store.ReadRun(r.Context(), key); err != nil {
		fileError(w, err)
		return nil
	}
	// Completed runs expose an empty list and reject stale replies.
	return &engine.Scheduler{Store: s.service.Store, Key: key}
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
		var input *HumanInput
		if item.Input != nil {
			input = &HumanInput{Type: HumanInputType(item.Input.Type), MaxLength: item.Input.MaxLength}
		}
		list = append(list, HumanRequest{Input: input, RequestId: item.ID, NodeId: item.NodeID, Prompt: item.Prompt, Deadline: item.Deadline})
	}
	writeJSON(w, http.StatusOK, list)
}

// JSON v2 rejects duplicate names, invalid UTF-8 and unpaired surrogates.
// A single map entry also rules out mixed answers and extra fields.
func humanResponse(body io.Reader) (action.HumanResponse, error) {
	var fields map[string]any
	if err := json.UnmarshalRead(body, &fields); err != nil || len(fields) != 1 {
		return action.HumanResponse{}, workflow.ErrInvalid
	}
	if approved, ok := fields["approved"].(bool); ok {
		return action.HumanResponse{Approved: &approved}, nil
	}
	if value, ok := fields["value"].(string); ok {
		return action.HumanResponse{Value: &value}, nil
	}
	return action.HumanResponse{}, workflow.ErrInvalid
}

func (s server) RespondHuman(w http.ResponseWriter, r *http.Request, id RunId, requestID uuid.UUID) {
	run := s.humanRun(w, r, id)
	if run == nil {
		return
	}
	// Allow 1024 code points even when escaped as surrogate pairs.
	response, err := humanResponse(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		humanError(w, err)
		return
	}
	if run.Inbox == nil {
		humanError(w, engine.ErrNotPending)
		return
	}
	if err = run.Inbox.Reply(r.Context(), requestID, response); err != nil {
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
