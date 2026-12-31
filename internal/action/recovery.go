package action

import (
	"context"

	"github.com/version-1/amida/internal/artifact"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workspace"
)

// Resume preserves validation, artifact ownership and the old diagnostic log.
func (t *AgentTurn) Resume(active *codex.ActiveTurn) {
	t.ActiveTurn = active
	t.events = codex.TurnResult{Scope: active.Scope, Generation: active.Generation, AttemptID: t.original.Turn.AttemptID}
}

// Retry retains the resolved input in memory only. If it is no longer
// available we must not resolve new values and send different instructions.
func (t *AgentTurn) Retry(ctx context.Context, s *codex.Supervisor, db *store.Store, id string, checkpoint func() error) (*AgentTurn, error) {
	a := t.original
	key, err := a.sessionKey()
	if err != nil {
		return nil, err
	}
	session, found, err := db.Session(ctx, key)
	if err != nil {
		return nil, err
	}
	if !found || session.ThreadID != t.ThreadID || a.Turn.Cwd != t.work.Path() {
		return nil, codex.ErrUnknownTurn
	}
	a.Turn.AttemptID = id
	a.Turn.Diagnostics = s.Diagnostics(t.source.RunKey, a.GraphRunID, a.NodeRunID, t.secrets)
	active, err := a.Start(ctx, s, db, checkpoint)
	if err != nil {
		return nil, err
	}
	next := &AgentTurn{original: a, diagnostics: a.Turn.Diagnostics, plan: t.plan, files: t.files, work: t.work, source: t.source, secrets: t.secrets}
	next.Resume(active)
	return next, nil
}

// RestoreAgentTurn reconstructs only the output consumer. It cannot issue
// a new turn or reconstruct the original prompt.
func RestoreAgentTurn(p *AgentPlan, db *store.Store, key store.RunKey, work workspace.Workspace, node, attempt string, active *codex.ActiveTurn) *AgentTurn {
	t := &AgentTurn{plan: p, files: artifact.New(db), work: work,
		source: artifact.Output{RunKey: key, NodeRunID: node, MediaType: "application/octet-stream"}}
	t.original.Turn.AttemptID = attempt
	t.Resume(active)
	return t
}
