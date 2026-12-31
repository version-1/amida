package codex

import (
	"bytes"
	"encoding/json"

	"github.com/version-1/amida/internal/codex/protocol/generated"
)

// TurnResult receives events from the shared dispatcher. turn/completed
// can omit items, so retain the last complete message, never deltas.
type TurnResult struct {
	Scope
	Generation uint64
	AttemptID  string
	text       string
	invalid    bool
	done       bool
}

type Outcome struct {
	Status string
	Text   string
}

func (r *TurnResult) Matches(e Event) bool {
	return !r.done && r.Scope == e.Scope && r.Generation == e.Generation && r.AttemptID == e.AttemptID
}

func (r *TurnResult) Accept(e Event) (Outcome, bool) {
	if !r.Matches(e) {
		return Outcome{}, false
	}
	switch e.Method {
	case "item/completed":
		var item generated.ItemCompletedNotification
		if json.Unmarshal(e.Params, &item) != nil || item.ThreadID != r.ThreadID || item.TurnID != r.TurnID {
			r.invalid = true
		} else {
			r.consume(item.Item)
		}
	case "turn/completed":
		r.done = true
		var n generated.TurnCompletedNotification
		var status string
		if json.Unmarshal(e.Params, &n) != nil || n.ThreadID != r.ThreadID || n.Turn.ID != r.TurnID || json.Unmarshal(n.Turn.Status, &status) != nil {
			return Outcome{}, true
		}
		if status != "completed" {
			return Outcome{Status: status}, true
		}
		if len(n.Turn.Error) > 0 && !bytes.Equal(n.Turn.Error, []byte("null")) {
			return Outcome{Status: "failed"}, true
		}
		for _, item := range n.Turn.Items {
			r.consume(item)
		}
		if r.invalid {
			return Outcome{}, true
		}
		return Outcome{Status: status, Text: r.text}, true
	}
	return Outcome{}, false
}

func (r *TurnResult) consume(raw json.RawMessage) {
	var item struct{ Type, Phase, Text string }
	if json.Unmarshal(raw, &item) != nil || item.Type == "" {
		r.invalid = true
		return
	}
	if item.Type == "agentMessage" && (item.Phase == "" || item.Phase == "final_answer") {
		r.text = item.Text
	}
}
