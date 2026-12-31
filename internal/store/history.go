package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store/internal/db"
)

var (
	ErrRunConflict  = errors.New("run position changed")
	ErrStaleAttempt = errors.New("attempt is not running")
)

type RunKey struct {
	InstanceID uuid.UUID
	RunID      uuid.UUID
}

// RunState is the scheduler's checkpoint. Keys identify executions, not
// definition nodes, so repeated invocations can coexist.
type RunState struct {
	Status         string
	Data           json.RawMessage `json:",omitempty"`
	Remaining      *time.Duration  // Workflow
	GraphRemaining *time.Duration
	MeasuredAt     time.Time
	Nodes          map[string]NodeState
	Branches       map[string]BranchState
	Waits          map[string]WaitState
}

type NodeState struct {
	Approvals       int `json:",omitempty"`
	NodeID          string
	Status          string
	Remaining       *time.Duration
	ActionRemaining *time.Duration
	Data            json.RawMessage `json:",omitempty"`
}

type BranchState struct {
	EdgeID    string
	JoinID    string
	Status    string
	Workspace string
}

type WaitState struct {
	Kind     string
	Deadline *time.Time
	Data     json.RawMessage `json:",omitempty"`
}

type Attempt struct {
	NodeRunID string
	ID        string
	Status    string
	Result    json.RawMessage `json:",omitempty"`
}

const WaitingApproval = "waiting_approval"
const AttemptRunning = "running"
const HumanApproval = "human_approval"
const WaitingRecovery = "waiting_recovery"

// Attempts are store-managed. Only the last attempt of a node can finish.
type Checkpoint struct {
	State    RunState
	Attempts map[string][]Attempt
}

type Snapshot struct {
	Checkpoint
	Definition json.RawMessage
	Position   int64
}

type Event struct {
	Kind    string
	Payload json.RawMessage
}

type RecordedEvent struct {
	Event
	Position int64
}

func (s *Store) CreateRun(ctx context.Context, key RunKey, definition json.RawMessage, initial RunState, event Event) error {
	if key.RunID == uuid.Nil || !json.Valid(definition) || initial.Status == "" {
		return errors.New("invalid run")
	}
	state, err := json.Marshal(Checkpoint{State: initial, Attempts: make(map[string][]Attempt)})
	if err != nil {
		return err
	}
	return s.commitEvent(ctx, key, 1, event, func(q *db.Queries) error {
		return q.InsertRun(ctx, db.InsertRunParams{
			InstanceID: key.InstanceID.String(), ID: key.RunID.String(), Definition: string(definition), State: string(state),
		})
	})
}

// UnfinishedRunIDs excludes terminal history before loading definitions and attempts.
func (s *Store) UnfinishedRunIDs(ctx context.Context, instance uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM runs WHERE instance_id=?
 AND json_extract(state,'$.State.Status') IN ('ready','running','waiting') ORDER BY id`, instance.String())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RunIDs allows recovery without retaining an in-memory index.
func (s *Store) RunIDs(ctx context.Context, instanceID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := db.New(s.db).RunIDs(ctx, instanceID.String())
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i], err = uuid.Parse(row)
		if err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func (s *Store) ReadRun(ctx context.Context, key RunKey) (Snapshot, error) {
	row, err := db.New(s.db).ReadRun(ctx, db.ReadRunParams{InstanceID: key.InstanceID.String(), ID: key.RunID.String()})
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{Definition: json.RawMessage(row.Definition), Position: row.Position}
	if err := json.Unmarshal([]byte(row.State), &snapshot.Checkpoint); err != nil {
		return Snapshot{}, err
	}
	return snapshot, nil
}

// RunUpdate replaces the scheduler state and optionally starts or finishes
// one attempt. A completion carries the ID supplied by the worker.
type RunUpdate struct {
	ExpectedPosition int64
	State            RunState
	Attempt          *Attempt
	Event            Event
}

func (s *Store) UpdateRun(ctx context.Context, key RunKey, update RunUpdate) error {
	current, err := s.ReadRun(ctx, key)
	if err != nil {
		return err
	}
	if current.Position != update.ExpectedPosition {
		return ErrRunConflict
	}
	if update.State.Status == "" {
		return errors.New("empty run status")
	}
	if update.Attempt != nil {
		// A Codex approval pauses the worker's budget but leaves its
		// invocation active. Validate completion against that same attempt.
		id := update.Attempt.NodeRunID
		if node := current.State.Nodes[id]; node.Status == WaitingApproval {
			node.Status = AttemptRunning
			current.State.Nodes[id] = node
		}
		if err := current.applyAttempt(*update.Attempt, update.State); err != nil {
			return err
		}
	}
	// A state-only update must not bypass the worker ID check.
	for id, attempts := range current.Attempts {
		if attempts[len(attempts)-1].Status == AttemptRunning && update.State.Nodes[id].Status != AttemptRunning && update.State.Nodes[id].Status != WaitingApproval {
			return ErrStaleAttempt
		}
	}
	current.State = update.State
	state, err := json.Marshal(current.Checkpoint)
	if err != nil {
		return err
	}
	// Use a conditional first write so another SQLite connection cannot
	// invalidate the attempt check or cause a read-to-write lock upgrade.
	return s.commitEvent(ctx, key, current.Position+1, update.Event, func(q *db.Queries) error {
		n, err := q.AdvanceRun(ctx, db.AdvanceRunParams{
			InstanceID: key.InstanceID.String(), ID: key.RunID.String(), Position: current.Position, State: string(state),
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrRunConflict
		}
		return nil
	})
}

func (c *Checkpoint) applyAttempt(a Attempt, next RunState) error {
	if a.NodeRunID == "" || a.ID == "" || a.Status == "" {
		return errors.New("invalid attempt")
	}
	history := c.Attempts[a.NodeRunID]
	last := len(history) - 1
	running := last >= 0 && history[last].Status == AttemptRunning
	if a.Status == AttemptRunning {
		if running || next.Nodes[a.NodeRunID].Status != AttemptRunning {
			return ErrStaleAttempt
		}
		for _, old := range history {
			if old.ID == a.ID {
				return ErrStaleAttempt
			}
		}
		c.Attempts[a.NodeRunID] = append(history, a)
		return nil
	}
	if last < 0 || history[last].ID != a.ID {
		return ErrStaleAttempt
	}
	// Manual decisions must match the pending attempt and consume its wait.
	if !running || c.State.Nodes[a.NodeRunID].Status != AttemptRunning {
		id := a.NodeRunID
		_, stillWaiting := next.Waits[id]
		wait := c.State.Waits[id]
		valid := wait.Kind == HumanApproval && c.State.Nodes[id].Status == "waiting" &&
			(a.Status == "succeeded" || a.Status == "failed" || a.Status == "retrying")
		if wait.Kind == WaitingRecovery && c.State.Nodes[id].Status == WaitingRecovery {
			var r struct{ AttemptID, Decision string }
			valid = json.Unmarshal(wait.Data, &r) == nil && r.AttemptID == a.ID &&
				(r.Decision == "fail" && a.Status == "failed" || r.Decision == "cancel" && a.Status == "cancelled")
		}
		if history[last].Status != "waiting" || !valid || stillWaiting || next.Nodes[id].Status != a.Status {
			return ErrStaleAttempt
		}
	}
	history[last] = a
	return nil
}

func (s *Store) commitEvent(ctx context.Context, key RunKey, position int64, event Event, write func(*db.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := db.New(tx)
	if err := write(q); err != nil {
		return err
	}
	payload := event.Payload
	if event.Kind == "recovery_decided" {
		if err := recordRecovery(ctx, tx, key, payload); err != nil {
			return err
		}
	}
	if payload == nil {
		payload = json.RawMessage("null")
	}
	if err := q.AppendEvent(ctx, db.AppendEventParams{
		InstanceID: key.InstanceID.String(), RunID: key.RunID.String(), Position: position, Kind: event.Kind, Payload: string(payload),
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// EventsAfter returns committed events strictly after the supplied position.
// Zero starts at the creation event. An unknown run is distinct from an empty page.
func (s *Store) EventsAfter(ctx context.Context, key RunKey, position, limit int64) ([]RecordedEvent, error) {
	if position < 0 || limit <= 0 {
		return nil, errors.New("invalid event range")
	}
	q := db.New(s.db)
	rows, err := q.EventsAfter(ctx, db.EventsAfterParams{
		InstanceID: key.InstanceID.String(), RunID: key.RunID.String(), Position: position, Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		_, err = q.RunPosition(ctx, db.RunPositionParams{InstanceID: key.InstanceID.String(), ID: key.RunID.String()})
		return nil, err
	}
	events := make([]RecordedEvent, len(rows))
	for i, row := range rows {
		events[i] = RecordedEvent{Position: row.Position, Event: Event{Kind: row.Kind, Payload: json.RawMessage(row.Payload)}}
	}
	return events, nil
}
