package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/version-1/amida/internal/store"
)

const maxEventID = 1<<53 - 1

func (s server) eventKey(w http.ResponseWriter, r *http.Request, id RunId) (store.RunKey, bool) {
	if s.run != nil && !RequireResource(s.run, id, w, r) {
		return store.RunKey{}, false
	}
	if s.service.Store == nil {
		unavailable(w)
		return store.RunKey{}, false
	}
	run, err := uuid.Parse(id)
	if err != nil || run.String() != id {
		deny(w, 404)
		return store.RunKey{}, false
	}
	return store.RunKey{InstanceID: Instance(r), RunID: run}, true
}

func (s server) streamEvents(w http.ResponseWriter, r *http.Request, id RunId) {
	key, ok := s.eventKey(w, r, id)
	if !ok {
		return
	}
	// Require a decimal SSE ID in the browser's safe integer range.
	var cursor int64
	if raw := r.Header.Get("Last-Event-ID"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 53)
		if err != nil {
			invalid(w)
			return
		}
		cursor = int64(n)
	}

	// Include the cursor itself to distinguish an expired position from an
	// idle subscriber. All later reads are strictly after the last flush.
	ctx, db := r.Context(), s.service.Store
	rows, err := db.EventsAfter(ctx, key, max(0, cursor-1), 64)
	if err != nil {
		fileError(w, err)
		return
	}
	if cursor > 0 && len(rows) > 0 && rows[0].Position == cursor {
		rows = rows[1:]
	} else if cursor > 0 {
		cursorUnavailable(w)
		return
	}
	events, ok := eventPage(id, rows, cursor)
	if !ok {
		cursorUnavailable(w)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	if controller.Flush() != nil {
		return
	}
	mask := s.service.Secrets.OutputMask()
	for ctx.Err() == nil {
		for _, event := range events {
			if ctx.Err() != nil {
				return
			}
			if WriteRunEvent(w, mask, event) != nil || controller.Flush() != nil {
				return
			}
			cursor = int64(event.EventId)
		}
		if len(rows) == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
		rows, err = db.EventsAfter(ctx, key, cursor, 64)
		// After headers have been sent, closing lets the next request return 409.
		events, ok = eventPage(id, rows, cursor)
		if err != nil || !ok {
			return
		}
	}
}

func cursorUnavailable(w http.ResponseWriter) {
	writeJSON(w, 409, ApiError{Code: "cursor_unavailable", Message: "Refresh the Run snapshot"})
}

func eventPage(id RunId, rows []store.RecordedEvent, cursor int64) ([]RunEvent, bool) {
	events := make([]RunEvent, 0, len(rows))
	for _, row := range rows {
		cursor++
		if row.Position != cursor || row.Position > maxEventID || row.Kind == "" {
			return nil, false
		}
		var payload map[string]any
		if row.Kind != "log" {
			decoder := json.NewDecoder(bytes.NewReader(row.Payload))
			decoder.UseNumber()
			if decoder.Decode(&payload) != nil {
				return nil, false
			}
		}
		if payload == nil {
			payload = map[string]any{}
		}
		events = append(events, RunEvent{RunId: id, EventId: int(row.Position), Type: row.Kind, Version: 1, Payload: payload})
	}
	return events, true
}

func (s server) GetRunLog(w http.ResponseWriter, r *http.Request, id RunId, eventID EventId) {
	key, ok := s.eventKey(w, r, id)
	if !ok {
		return
	}
	if eventID < 1 || eventID > maxEventID {
		invalid(w)
		return
	}
	rows, err := s.service.Store.EventsAfter(r.Context(), key, int64(eventID)-1, 1)
	if err != nil {
		fileError(w, err)
		return
	}
	if len(rows) != 1 || rows[0].Position != int64(eventID) || rows[0].Kind != "log" {
		deny(w, 404)
		return
	}
	var log struct{ Text *string }
	if json.Unmarshal(rows[0].Payload, &log) != nil || log.Text == nil {
		writeJSON(w, 500, ApiError{Code: "log_error", Message: "Cannot read log"})
		return
	}
	text, err := s.service.Secrets.OutputMask().Event(*log.Text)
	if err != nil {
		writeJSON(w, 500, ApiError{Code: "log_error", Message: "Cannot read log"})
		return
	}
	writeJSON(w, 200, map[string]json.RawMessage{"text": text})
}
