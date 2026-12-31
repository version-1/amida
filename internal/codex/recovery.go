package codex

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/version-1/amida/internal/codex/protocol/generated"
	"github.com/version-1/amida/internal/store"
)

var ErrUnknownTurn = errors.New("turn outcome unknown")

// Interrupt acknowledges only the request. Do not release the reservation.
func (a *ActiveTurn) Interrupt(ctx context.Context) error {
	if a.ThreadID == "" || a.TurnID == "" || a.Transport == nil || a.Generation != a.Transport.generation {
		return ErrUnknownTurn
	}
	return a.Transport.Call(ctx, "turn/interrupt", generated.TurnInterruptParams{ThreadID: a.ThreadID, TurnID: a.TurnID}, &generated.TurnInterruptResponse{})
}

type TurnObservation struct {
	History    []string
	Running    bool
	Stopped    bool
	Completion *Event
}

// Reconcile never starts a turn or guesses the ID from the last message.
func (t *Transport) Reconcile(ctx context.Context, a store.CodexAttempt) (obs TurnObservation, err error) {
	var history []string
	defer func() { obs.History = history }()
	record := func(turn generated.Turn) {
		var status string
		if json.Unmarshal(turn.Status, &status) == nil && len(history) < 100 {
			history = append(history, turn.ID+" "+status)
		}
	}
	if a.ThreadID == "" || a.AttemptID == "" || a.Active != 1 {
		return TurnObservation{}, ErrUnknownTurn
	}
	var reply generated.ThreadResumeResponse
	if err := t.Call(ctx, "thread/resume", generated.ThreadResumeParams{ThreadID: a.ThreadID, Cwd: &a.Cwd}, &reply); err != nil {
		return TurnObservation{}, err
	}
	if reply.Thread.ID != a.ThreadID {
		return TurnObservation{}, ErrUnknownTurn
	}
	if err := t.Bind(Scope{ThreadID: a.ThreadID}, a.ThreadID); err != nil {
		return TurnObservation{}, err
	}
	cursor := reply.TurnsBackwardsCursor
	stopped := false
	for _, turn := range reply.Thread.Turns {
		record(turn)
		if a.TurnID == "" {
			continue
		}
		if turn.ID == a.TurnID {
			if partial(turn) {
				stopped = true
				cursor = nil
				break
			}
			return t.observe(a, turn)
		}
	}
	if a.TurnID == "" {
		return TurnObservation{}, ErrUnknownTurn
	}
	seen := map[string]bool{}
	for {
		params := map[string]any{"threadId": a.ThreadID, "sortDirection": "desc", "itemsView": "full", "limit": 50}
		if cursor != nil {
			if *cursor == "" || seen[*cursor] {
				return TurnObservation{Stopped: stopped}, ErrUnknownTurn
			}
			params["cursor"] = *cursor
			seen[*cursor] = true
		}
		var page struct {
			Data       []generated.Turn
			NextCursor *string
		}
		if err := t.Call(ctx, "thread/turns/list", params, &page); err != nil {
			return TurnObservation{Stopped: stopped}, err
		}
		for _, turn := range page.Data {
			record(turn)
			if turn.ID == a.TurnID {
				return t.observe(a, turn)
			}
		}
		cursor = page.NextCursor
		if cursor == nil {
			return TurnObservation{Stopped: stopped}, ErrUnknownTurn
		}
	}
}

func partial(turn generated.Turn) bool {
	var status, view string
	if json.Unmarshal(turn.Status, &status) != nil || status != "completed" {
		return false
	}
	if len(turn.ItemsView) > 0 && (json.Unmarshal(turn.ItemsView, &view) != nil || view != "full") {
		return true
	}
	var result TurnResult
	for _, item := range turn.Items {
		result.consume(item)
	}
	return result.text == ""
}

func (t *Transport) observe(a store.CodexAttempt, turn generated.Turn) (TurnObservation, error) {
	scope := Scope{a.ThreadID, a.TurnID}
	var status string
	if json.Unmarshal(turn.Status, &status) != nil {
		return TurnObservation{}, ErrUnknownTurn
	}
	switch status {
	case "inProgress":
		if err := t.Bind(scope, a.AttemptID); err != nil {
			return TurnObservation{}, err
		}
		return TurnObservation{Running: true}, nil
	case "completed", "failed", "interrupted":
		if partial(turn) {
			return TurnObservation{Stopped: true}, ErrUnknownTurn
		}
		body, err := json.Marshal(generated.TurnCompletedNotification{ThreadID: a.ThreadID, Turn: turn})
		if err != nil {
			return TurnObservation{}, err
		}
		return TurnObservation{Stopped: true, Completion: &Event{Generation: t.generation, Scope: scope, AttemptID: a.AttemptID, Method: "turn/completed", Params: body}}, nil
	}
	return TurnObservation{}, ErrUnknownTurn
}
