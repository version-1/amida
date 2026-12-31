package action

import (
	"context"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/store"
)

// BranchPath contains unique branch execution IDs, outermost first.
// Pop the joined branch before resolving the next session.
type AgentAttempt struct {
	InstanceID                     uuid.UUID
	RunID                          string
	GraphRunID, NodeRunID, Session string
	BranchPath                     []string
	Turn                           codex.TurnRequest
}

func (a AgentAttempt) sessionKey() (store.SessionKey, error) {
	parts := []string{"node", a.NodeRunID}
	if a.Session != "" {
		parts = append([]string{"graph", a.GraphRunID, a.Session}, a.BranchPath...)
	}
	if a.InstanceID == uuid.Nil || a.NodeRunID == "" {
		return store.SessionKey{}, errors.New("missing instance or node run")
	}
	for _, part := range parts {
		if part == "" || !utf8.ValidString(part) {
			return store.SessionKey{}, errors.New("invalid session scope")
		}
	}
	key, err := json.Marshal(parts)
	return store.SessionKey{InstanceID: a.InstanceID.String(), SessionKey: string(key)}, err
}

func (a AgentAttempt) Start(ctx context.Context, server *codex.Supervisor, db *store.Store, checkpoint func() error) (*codex.ActiveTurn, error) {
	key, err := a.sessionKey()
	if err != nil {
		return nil, err
	}
	a.Turn.NodeID = a.NodeRunID
	a.Turn.RunID = a.RunID
	if a.Turn.RunID == "" {
		a.Turn.RunID = a.GraphRunID
	}
	return server.StartTurn(ctx, db, key, a.Turn, checkpoint)
}
