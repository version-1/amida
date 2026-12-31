package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Close diagnostics in the decision transaction. Keep the reservation for
// an unconfirmed turn, even after the user gives up on the node.
func recordRecovery(ctx context.Context, tx *sql.Tx, key RunKey, payload json.RawMessage) error {
	var r struct {
		AttemptID, Decision string
		Stopped             bool
	}
	if err := json.Unmarshal(payload, &r); err != nil {
		return err
	}
	status := map[string]string{"fail": "failed", "cancel": "cancelled", "retry": "retried"}[r.Decision]
	if status == "" {
		return ErrStaleAttempt
	}
	_, err := tx.ExecContext(ctx, `UPDATE attempt_history SET status=?,failure='recovery',finished_at=strftime('%Y-%m-%dT%H:%M:%fZ','now')
 WHERE instance_id=? AND run_id=? AND attempt_id=? AND finished_at IS NULL`, status, key.InstanceID.String(), key.RunID.String(), r.AttemptID)
	if err != nil || !r.Stopped || r.Decision == "retry" {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE codex_attempts SET active=0 WHERE attempt_id=? AND EXISTS
 (SELECT 1 FROM attempt_history WHERE instance_id=? AND run_id=? AND attempt_id=?)`, r.AttemptID, key.InstanceID.String(), key.RunID.String(), r.AttemptID)
	return err
}

// Preserve the open log so the replacement process can append the final result.
func (s *Store) HoldTurn(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE attempt_history SET status='waiting_recovery'
 WHERE attempt_id=? AND finished_at IS NULL AND EXISTS
 (SELECT 1 FROM codex_attempts WHERE attempt_id=? AND active=1)`, id, id)
	return err
}
