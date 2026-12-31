package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

func (s server) ListApprovals(w http.ResponseWriter, r *http.Request) {
	if s.service.Store == nil {
		unavailable(w)
		return
	}
	list, err := s.service.Store.Approvals(r.Context(), Instance(r))
	if err != nil {
		deny(w, 500)
		return
	}
	writeJSON(w, 200, list)
}

func (s server) AnswerApproval(w http.ResponseWriter, r *http.Request, id string) {
	if s.app == nil || s.app.Approvals == nil {
		unavailable(w)
		return
	}
	var body AnswerApprovalJSONRequestBody
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&body) != nil || body.Decision == "" || d.Decode(new(any)) != io.EOF {
		deny(w, 400)
		return
	}
	ok, err := s.app.Approvals.Answer(r.Context(), Instance(r), id, body.Decision)
	if err != nil {
		deny(w, 500)
		return
	}
	if !ok {
		writeJSON(w, 409, ApiError{Code: "invalid_approval", Message: "Approval or decision unavailable"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
}

func (s server) StreamApprovals(w http.ResponseWriter, r *http.Request) {
	if s.service.Store == nil {
		unavailable(w)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	if s.app == nil || s.app.Approvals == nil {
		unavailable(w)
		return
	}
	var last []byte
	for {
		changed := s.app.Approvals.Changed()
		list, err := s.service.Store.Approvals(r.Context(), Instance(r))
		if err != nil {
			return
		}
		data, err := json.Marshal(list)
		if err != nil {
			return
		}
		if !bytes.Equal(data, last) {
			if _, err = fmt.Fprintf(w, "event: approvals\ndata: %s\n\n", data); err != nil {
				return
			}
			if http.NewResponseController(w).Flush() != nil {
				return
			}
			last = data
		}
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		}
	}
}
