package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/version-1/amida/internal/project"
)

// WriteRunEvent masks the payload, preserving the protocol fields and cursor.
func WriteRunEvent(w io.Writer, mask *project.Mask, event RunEvent) error {
	payload, err := mask.Event(event.Payload)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(struct {
		RunEvent
		Payload json.RawMessage `json:"payload"`
	}{event, payload})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "id: %d\ndata: %s\n\n", event.EventId, raw)
	return err
}

func secretResult(w http.ResponseWriter, err error) {
	switch err {
	case nil:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	case project.ErrInvalidSecret:
		invalid(w)
	default:
		writeJSON(w, 503, ApiError{Code: "secret_unavailable", Message: "Secret unavailable"})
	}
}

func (h projects) ListSecrets(w http.ResponseWriter, r *http.Request) {
	names, err := h.service.Secrets.List(Instance(r))
	if err != nil {
		secretResult(w, err)
		return
	}
	writeJSON(w, 200, names)
}
func (h projects) PutSecret(w http.ResponseWriter, r *http.Request, name SecretRef) {
	var body PutSecretJSONRequestBody
	if !decode(w, r, &body) {
		return
	}
	if body.Value == nil {
		invalid(w)
		return
	}
	secretResult(w, h.service.Secrets.Put(Instance(r), name, *body.Value))
}
func (h projects) RevokeSecret(w http.ResponseWriter, r *http.Request, name SecretRef) {
	secretResult(w, h.service.Secrets.Revoke(Instance(r), name))
}
