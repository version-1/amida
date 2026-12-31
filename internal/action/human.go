package action

import (
	"strings"
	"unicode/utf8"

	"github.com/version-1/amida/internal/workflow"
)

// Human is a fixed approval prompt. Resolved secrets are never interpolated.
type Human struct {
	Prompt string `json:"prompt"`
}

func (h Human) Validate() error {
	if !utf8.ValidString(h.Prompt) || strings.TrimSpace(h.Prompt) == "" {
		return workflow.ErrInvalid
	}
	return nil
}
