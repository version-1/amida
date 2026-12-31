package action

import (
	"encoding/json"

	"github.com/version-1/amida/internal/workflow"
)

// GraphCall resolves only against the snapshot captured at Workflow start.
type GraphCall struct {
	Type      string
	Inline    json.RawMessage
	Shared    *struct{ Path, Version string }
	Workspace string
}

func (a GraphCall) Resolve(snapshot workflow.Snapshot) (json.RawMessage, error) {
	if a.Type != "graph" || (a.Inline == nil) == (a.Shared == nil) ||
		(a.Workspace != "" && a.Workspace != "inherit" && a.Workspace != "isolated") {
		return nil, workflow.ErrInvalid
	}
	if a.Shared != nil {
		return snapshot.Graph(a.Shared.Path, a.Shared.Version)
	}
	return a.Inline, nil
}
