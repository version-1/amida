package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
)

type Usage struct {
	Input     *int64 `json:"inputTokens"`
	Output    *int64 `json:"outputTokens"`
	Cached    *int64 `json:"cachedInputTokens"`
	Reasoning *int64 `json:"reasoningOutputTokens"`
}

type AttemptHistory struct {
	AttemptID  string  `json:"attemptId"`
	GraphRunID string  `json:"graphRunId"`
	NodeRunID  string  `json:"nodeRunId"`
	ThreadID   string  `json:"threadId"`
	TurnID     string  `json:"turnId"`
	Generation int64   `json:"generation"`
	Model      string  `json:"model"`
	Effort     string  `json:"effort"`
	Started    string  `json:"startedAt"`
	Finished   *string `json:"finishedAt"`
	Status     string  `json:"status"`
	Failure    string  `json:"failure"`
	Usage      Usage   `json:"usage"`
}

func (s *Store) BeginHistory(ctx context.Context, key RunKey, graph, node, attempt string) error {
	return historyChanged(s.db.ExecContext(ctx, `INSERT INTO attempt_history(attempt_id,instance_id,run_id,graph_run_id,node_run_id)
 SELECT a.attempt_id,s.instance_id,?,?,? FROM codex_attempts a JOIN codex_sessions s USING(thread_id)
 WHERE a.attempt_id=? AND s.instance_id=? AND a.active=1`, key.RunID.String(), graph, node, attempt, key.InstanceID.String()))
}

func (s *Store) AppendMaskedLine(ctx context.Context, attempt string, line json.RawMessage) error {
	return historyChanged(s.db.ExecContext(ctx, `INSERT INTO attempt_lines(attempt_id,line)
 SELECT attempt_id,? FROM attempt_history WHERE attempt_id=? AND finished_at IS NULL`, string(line), attempt))
}

func (s *Store) SaveUsage(ctx context.Context, attempt string, u Usage) error {
	data, err := json.Marshal(u)
	if err != nil {
		return err
	}
	return historyChanged(s.db.ExecContext(ctx, "UPDATE attempt_history SET usage=? WHERE attempt_id=? AND finished_at IS NULL", string(data), attempt))
}

func (s *Store) EndHistory(ctx context.Context, attempt, status, failure string) error {
	return historyChanged(s.db.ExecContext(ctx, `UPDATE attempt_history SET status=?,failure=?,finished_at=strftime('%Y-%m-%dT%H:%M:%fZ','now')
 WHERE attempt_id=? AND finished_at IS NULL`, status, failure, attempt))
}

func (s *Store) AttemptHistory(ctx context.Context, key RunKey) ([]AttemptHistory, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT h.attempt_id,h.graph_run_id,h.node_run_id,a.thread_id,a.turn_id,a.generation,a.model,a.effort,h.started_at,h.finished_at,h.status,h.failure,h.usage
 FROM attempt_history h JOIN codex_attempts a USING(attempt_id)
 WHERE h.instance_id=? AND h.run_id=? ORDER BY h.rowid`, key.InstanceID.String(), key.RunID.String())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []AttemptHistory{}
	for rows.Next() {
		var h AttemptHistory
		var usage string
		if err = rows.Scan(&h.AttemptID, &h.GraphRunID, &h.NodeRunID, &h.ThreadID, &h.TurnID, &h.Generation, &h.Model, &h.Effort, &h.Started, &h.Finished, &h.Status, &h.Failure, &usage); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(usage), &h.Usage); err != nil {
			return nil, err
		}
		list = append(list, h)
	}
	return list, rows.Err()
}

// Read one line at a time so a slow download cannot monopolize the SQLite connection.
func (s *Store) WriteAttemptLog(ctx context.Context, key RunKey, attempt string, w io.Writer) error {
	var end, pos int64
	err := s.db.QueryRowContext(ctx, `SELECT coalesce((SELECT max(position) FROM attempt_lines WHERE attempt_id=h.attempt_id),0)
 FROM attempt_history h WHERE instance_id=? AND run_id=? AND attempt_id=?`, key.InstanceID.String(), key.RunID.String(), attempt).Scan(&end)
	if err != nil {
		return err
	}
	for pos < end {
		var line string
		err = s.db.QueryRowContext(ctx, `SELECT position,line FROM attempt_lines WHERE attempt_id=? AND position>? AND position<=? ORDER BY position LIMIT 1`, attempt, pos, end).Scan(&pos, &line)
		if err == sql.ErrNoRows {
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		if _, err = io.WriteString(w, line+"\n"); err != nil {
			return err
		}
	}
	return nil
}

func historyChanged(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	return changedTurn(r.RowsAffected())
}
