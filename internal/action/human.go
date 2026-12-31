package action

import (
	"strings"
	"unicode/utf8"

	"github.com/version-1/amida/internal/workflow"
)

// Human requests approval unless a text input is specified. Resolved secrets are never interpolated.
type Human struct {
	Prompt string      `json:"prompt"`
	Input  *HumanInput `json:"input,omitempty"`
}

type HumanInput struct {
	Type      string `json:"type"`
	MaxLength int    `json:"max_length"`
}

type HumanResponse struct {
	Approved *bool
	Value    *string
}

func (h Human) Validate() error {
	if !utf8.ValidString(h.Prompt) || strings.TrimSpace(h.Prompt) == "" {
		return workflow.ErrInvalid
	}
	if i := h.Input; i != nil && (i.Type != "text" || i.MaxLength < 1 || i.MaxLength > 1024) {
		return workflow.ErrInvalid
	}
	return nil
}

// Output validates the response against the persisted request before the
// scheduler applies any additional Node output schema.
func (h Human) Output(r HumanResponse) (map[string]any, error) {
	if h.Validate() != nil {
		return nil, workflow.ErrInvalid
	}
	if h.Input == nil && r.Approved != nil && r.Value == nil {
		return map[string]any{"approved": *r.Approved}, nil
	}
	if h.Input != nil && r.Approved == nil && r.Value != nil {
		v := *r.Value
		if utf8.ValidString(v) && strings.TrimSpace(v) != "" && utf8.RuneCountInString(v) <= h.Input.MaxLength {
			return map[string]any{"value": v}, nil
		}
	}
	return nil, workflow.ErrInvalid
}
