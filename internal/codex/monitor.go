package codex

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/version-1/amida/internal/store"
)

// NextEvent leaves notifications for other workers in their original order.
func (a *ActiveTurn) NextEvent(ctx context.Context) (Event, error) {
	t := a.Transport
	q := &t.events
	for {
		q.mu.Lock()
		for i, e := range q.ready {
			if e.Scope == a.Scope && e.Generation == a.Generation {
				q.ready = slices.Delete(q.ready, i, i+1)
				q.mu.Unlock()
				return e, nil
			}
		}
		if q.changed == nil {
			q.changed = make(chan struct{})
		}
		changed := q.changed
		q.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return Event{}, ctx.Err()
		case <-t.Done():
			return Event{}, context.Cause(t.ctx)
		}
	}
}

// Reattach waits for the replacement process without restarting the shared
// server. A new generation must receive fresh approval IDs.
func (s *Supervisor) Reattach(ctx context.Context, db *store.Store, old *ActiveTurn, origin store.Approval) (*ActiveTurn, TurnObservation, error) {
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	saved, err := db.CodexAttempt(ctx, origin.AttemptID)
	if err != nil {
		return nil, TurnObservation{}, err
	}
	if saved.ThreadID != old.ThreadID || saved.TurnID != old.TurnID {
		return nil, TurnObservation{}, ErrUnknownTurn
	}
	if s.Approvals != nil {
		s.Approvals.finish(turnKey{old.Generation, old.Scope}, "disconnected")
	}
	for {
		st := s.Status()
		if st.State == "ready" && st.Generation != old.Generation {
			break
		}
		if st.State == "manual" || st.State == "stopped" || st.State == "unavailable" {
			return nil, TurnObservation{}, ErrUnknownTurn
		}
		select {
		case <-ctx.Done():
			return nil, TurnObservation{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	t, err := s.Acquire(saved.AttemptID, func() error { return db.HoldTurn(context.Background(), saved.AttemptID) })
	if err != nil {
		return nil, TurnObservation{}, err
	}
	obs, err := t.Reconcile(ctx, saved)
	for i, line := range obs.History {
		obs.History[i] = s.MaskEvidence(line)
	}
	if err != nil {
		s.Complete(t, saved.AttemptID)
		return nil, obs, err
	}
	key := turnKey{t.generation, old.Scope}
	if b := s.Approvals; b != nil && obs.Running {
		b.bind(key, approvalOrigin{origin, t.ctx, ApprovalWait(ctx)})
		context.AfterFunc(t.ctx, func() { b.finish(key, "disconnected") })
	}
	active := &ActiveTurn{Scope: old.Scope, Transport: t, Generation: t.generation, finish: func(ctx context.Context) error {
		if s.Approvals != nil {
			s.Approvals.finish(key, "cancelled")
		}
		s.Complete(t, saved.AttemptID)
		return db.FinishTurn(ctx, saved.AttemptID)
	}}
	return active, obs, nil
}

func (s *Supervisor) MaskEvidence(value string) string {
	b, err := s.mask.Event(value)
	var out string
	if err != nil || json.Unmarshal(b, &out) != nil {
		return "[REDACTED]"
	}
	return out
}
