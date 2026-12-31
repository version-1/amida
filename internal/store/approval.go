package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type Approval struct {
	ID         string          `json:"id"`
	InstanceID uuid.UUID       `json:"instanceId"`
	ProjectID  uuid.UUID       `json:"projectId"`
	RunID      string          `json:"runId"`
	NodeID     string          `json:"nodeId"`
	AttemptID  string          `json:"attemptId"`
	ThreadID   string          `json:"threadId"`
	TurnID     string          `json:"turnId"`
	Generation uint64          `json:"generation"`
	RequestID  string          `json:"requestId"`
	Method     string          `json:"method"`
	Operation  json.RawMessage `json:"operation"`
	Choices    []string        `json:"choices"`
	Deadline   time.Time       `json:"deadline"`
	Status     string          `json:"status"`
	Decision   string          `json:"decision"`
}

func (s *Store) SaveApproval(ctx context.Context, a Approval) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO codex_request_approvals(id,instance_id,generation,request_id,details,deadline,status) VALUES(?,?,?,?,?,?,'waiting_approval')`, a.ID, a.InstanceID, a.Generation, a.RequestID, string(data), a.Deadline.UnixMilli())
	return err
}

func (s *Store) RecordApproval(ctx context.Context, instance uuid.UUID, id, decision string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE codex_request_approvals SET status='recorded',decision=?
 WHERE instance_id=? AND id=? AND status='waiting_approval' AND deadline>unixepoch('subsec')*1000
 AND EXISTS(SELECT 1 FROM json_each(details,'$.choices') WHERE value=?)`, decision, instance, id, decision)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) CloseApproval(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE codex_request_approvals SET status=? WHERE id=? AND status IN ('waiting_approval','recorded')`, status, id)
	return err
}

func (s *Store) Approvals(ctx context.Context, instance uuid.UUID) ([]Approval, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT details,status,decision FROM codex_request_approvals WHERE instance_id=? ORDER BY rowid`, instance)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Approval{}
	for rows.Next() {
		var raw, status, decision string
		if err = rows.Scan(&raw, &status, &decision); err != nil {
			return nil, err
		}
		var a Approval
		if err = json.Unmarshal([]byte(raw), &a); err != nil {
			return nil, err
		}
		a.Status = status
		a.Decision = decision
		out = append(out, a)
	}
	return out, rows.Err()
}

// DisconnectRunApprovals retires request IDs belonging to the previous process
// before a restored turn can bind new requests.
func (s *Store) DisconnectRunApprovals(ctx context.Context, key RunKey) error {
	_, err := s.db.ExecContext(ctx, `UPDATE codex_request_approvals SET status='disconnected'
 WHERE instance_id=? AND json_extract(details,'$.runId')=? AND status IN ('waiting_approval','recorded')`, key.InstanceID, key.RunID.String())
	return err
}
