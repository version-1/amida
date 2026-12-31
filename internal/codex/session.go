package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/codex/protocol/generated"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
)

type Settings struct{ Model, Effort string }
type TurnRequest struct {
	Diagnostics    *Diagnostics
	AttemptID, Cwd string
	Action         Settings
	Input          []json.RawMessage
	OutputSchema   json.RawMessage

	RunID, NodeID string
}

var ErrConfiguration = errors.New("invalid codex turn configuration")

func (r TurnRequest) resolve(session store.Session, profile store.Profile, models []Model) (Settings, error) {
	chosen := Settings{Model: first(r.Action.Model, profile.Model, session.DefaultModel),
		Effort: first(r.Action.Effort, profile.Effort, session.DefaultEffort)}
	if chosen.Model == "" || chosen.Effort == "" {
		return Settings{}, fmt.Errorf("%w: missing model or effort", ErrConfiguration)
	}
	for _, m := range models {
		if m.ID == chosen.Model && slices.Contains(m.Efforts, chosen.Effort) {
			return chosen, nil
		}
	}
	return Settings{}, fmt.Errorf("%w: unsupported model or effort", ErrConfiguration)
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// Keep the slot until terminal state is durable, not just until turn/start returns.
func (s *Supervisor) lockSession(ctx context.Context, key store.SessionKey) (func(), error) {
	done := make(chan struct{})
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		current, busy := s.sessions.LoadOrStore(key, done)
		if !busy {
			return sync.OnceFunc(func() { s.sessions.Delete(key); close(done) }), nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-current.(chan struct{}):
		}
	}
}

type ActiveTurn struct {
	Scope
	Generation uint64
	Transport  *Transport
	finish     func(context.Context) error
}

// Complete is called after the dispatcher has persisted the terminal outcome.
func (a *ActiveTurn) Complete(ctx context.Context) error { return a.finish(ctx) }

func (s *Supervisor) StartTurn(ctx context.Context, db *store.Store, key store.SessionKey, r TurnRequest, checkpoint func() error) (result *ActiveTurn, err error) {
	if checkpoint == nil || key.InstanceID == "" || key.SessionKey == "" || !filepath.IsAbs(r.Cwd) || len(r.Input) == 0 {
		return nil, ErrConfiguration
	}
	if _, err := json.Marshal(r.Input); err != nil || len(r.OutputSchema) > 0 && !json.Valid(r.OutputSchema) {
		return nil, ErrConfiguration
	}
	instance, err := uuid.Parse(key.InstanceID)
	if err != nil {
		return nil, err
	}
	unlock, err := s.lockSession(ctx, key)
	if err != nil {
		return nil, err
	}
	// Trust, directory identity and defaults can change while queued.
	profile, err := (project.Service{Store: db}).ForExecution(ctx, instance)
	if err != nil {
		unlock()
		return nil, err
	}
	recoverAttempt := sync.OnceValue(func() error { defer unlock(); return checkpoint() })
	t, err := s.Acquire(r.AttemptID, recoverAttempt)
	if err != nil {
		unlock()
		return nil, err
	}
	release := func() { s.Complete(t, r.AttemptID); unlock() }
	active := false
	defer func() {
		if !active {
			release()
		}
	}()
	status := s.Status()
	if status.Generation != t.generation || status.State != "ready" {
		return nil, errors.New("codex generation changed")
	}
	session, err := t.session(ctx, db, key, r.Cwd)
	if err != nil {
		return nil, err
	}
	settings, err := r.resolve(session, profile, status.Models)
	if err != nil {
		return nil, err
	}
	reservation := store.TurnReservation{AttemptID: r.AttemptID, ThreadID: session.ThreadID, Generation: int64(t.generation), Model: settings.Model, Effort: settings.Effort, Cwd: r.Cwd}
	if err = db.ReserveTurn(ctx, reservation); err != nil {
		return nil, err
	}
	durable := context.WithoutCancel(ctx)
	finish := func(ctx context.Context) error {
		if err := db.FinishTurn(ctx, r.AttemptID); err != nil {
			return err
		}
		release()
		return nil
	}
	if d := r.Diagnostics; d != nil {
		if err = d.begin(durable, db, r); err != nil {
			return nil, errors.Join(err, finish(durable))
		}
		defer func() {
			if !active {
				if saved, lookupErr := db.CodexAttempt(durable, r.AttemptID); lookupErr == nil && saved.Active == 1 {
					err = errors.Join(err, db.HoldTurn(durable, r.AttemptID))
				} else {
					err = errors.Join(err, d.Finish(durable, "failed", "start"))
				}
			}
		}()
	}
	effort, _ := json.Marshal(settings.Effort)
	params := generated.TurnStartParams{ThreadID: session.ThreadID, Cwd: &r.Cwd, Model: &settings.Model, Effort: effort, Input: r.Input, OutputSchema: r.OutputSchema}
	var reply generated.TurnStartResponse
	err = t.Call(ctx, "turn/start", params, &reply)
	var rejected *RPCError
	if errors.As(err, &rejected) {
		return nil, errors.Join(err, finish(durable))
	}
	scope := Scope{ThreadID: session.ThreadID, TurnID: reply.Turn.ID}
	if err == nil {
		err = db.BindTurn(durable, r.AttemptID, scope.TurnID)
	}
	if err == nil {
		err = t.Bind(scope, r.AttemptID)
		// The child may exit just after returning its ID. Let the monitor
		// reconcile this durable binding with the replacement process.
		if err != nil && t.ctx.Err() != nil {
			active = true
			return &ActiveTurn{Scope: scope, Generation: t.generation, Transport: t, finish: finish}, nil
		}
	}
	if err != nil {
		// A lost reply or failed binding does not prove the server is idle.
		return nil, errors.Join(err, recoverAttempt())
	}
	if b := s.Approvals; b != nil && r.NodeID != "" && r.RunID != "" {
		k := turnKey{t.generation, scope}
		wait := ApprovalWait(ctx)
		b.bind(k, approvalOrigin{store.Approval{InstanceID: instance, ProjectID: profile.ProjectID, RunID: r.RunID, NodeID: r.NodeID, AttemptID: r.AttemptID}, ctx, wait})
		complete := finish
		stop := context.AfterFunc(t.ctx, func() { b.finish(k, "disconnected") })
		finish = func(ctx context.Context) error {
			if stop() {
				b.finish(k, "cancelled")
			}
			return complete(ctx)
		}
	}
	active = true
	return &ActiveTurn{Scope: scope, Generation: t.generation, Transport: t, finish: finish}, nil
}

func (t *Transport) session(ctx context.Context, db *store.Store, key store.SessionKey, cwd string) (store.Session, error) {
	session, found, err := db.Session(ctx, key)
	if err != nil {
		return session, err
	}
	if !found {
		var reply generated.ThreadStartResponse
		if err = t.Call(ctx, "thread/start", generated.ThreadStartParams{Cwd: &cwd}, &reply); err != nil {
			return session, err
		}
		// Snapshot before any overrides. A resumed thread can report the last
		// turn's overrides, so never refresh defaults from thread/resume.
		session = store.Session{InstanceID: key.InstanceID, SessionKey: key.SessionKey, ThreadID: reply.Thread.ID, DefaultModel: reply.Model}
		if len(reply.ReasoningEffort) > 0 && json.Unmarshal(reply.ReasoningEffort, &session.DefaultEffort) != nil {
			return session, ErrConfiguration
		}
		if err = db.SaveSession(ctx, session); err != nil {
			return session, err
		}
	} else {
		t.events.mu.Lock()
		loaded := t.events.bindings[Scope{ThreadID: session.ThreadID}] != ""
		t.events.mu.Unlock()
		if loaded {
			return session, nil
		}
		var reply generated.ThreadResumeResponse
		if err = t.Call(ctx, "thread/resume", generated.ThreadResumeParams{ThreadID: session.ThreadID, Cwd: &cwd}, &reply); err != nil {
			return session, err
		}
		if reply.Thread.ID != session.ThreadID {
			return session, errors.New("unexpected resumed thread")
		}
	}
	return session, t.Bind(Scope{ThreadID: session.ThreadID}, session.ThreadID)
}
