package codex

import (
	"encoding/json"
	"testing"
)

func TestTurnFinalMessage(t *testing.T) {
	scope := Scope{"thread", "turn"}
	r := TurnResult{Scope: scope, AttemptID: "retry", Generation: 2}
	event := Event{Scope: scope, Generation: 2, AttemptID: "retry", Method: "turn/completed",
		Params: json.RawMessage(`{"threadId":"thread","turn":{"id":"turn","status":"completed","items":[{"type":"agentMessage","text":"old"},{"type":"agentMessage","phase":"final_answer","text":"{}"},{"type":"agentMessage","phase":"commentary","text":"ignore"}]}}`)}
	for i := range 3 {
		other := event
		switch i {
		case 0:
			other.Generation--
		case 1:
			other.AttemptID = "first"
		case 2:
			other.TurnID = "other"
		}
		if _, ok := r.Accept(other); ok {
			t.Fatal(other)
		}
	}
	if out, ok := r.Accept(event); !ok || out.Text != "{}" || out.Status != "completed" {
		t.Fatal(out)
	}
}
