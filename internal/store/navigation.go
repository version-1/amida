package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

type NavigationRun struct {
	ID         string
	Definition json.RawMessage
	Status     string
	Waits      map[string]WaitState
	Successes  json.RawMessage
}

// NavigationRuns reads one consistent view without loading attempt results or logs.
func (s *Store) NavigationRuns(ctx context.Context, instance uuid.UUID, visit func(NavigationRun)) error {
	rows, err := s.db.QueryContext(ctx, `SELECT id, definition, json_extract(state,'$.State.Status'),
 coalesce(json_extract(state,'$.State.Waits'),'{}'),
 coalesce(json_extract(state,'$.State.Data.Successes'),'[]') FROM runs WHERE instance_id=? ORDER BY id`, instance.String())
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var run NavigationRun
		var definition, waits, successes []byte
		if err := rows.Scan(&run.ID, &definition, &run.Status, &waits, &successes); err != nil {
			return err
		}
		run.Definition = definition
		run.Successes = successes
		if err := json.Unmarshal(waits, &run.Waits); err != nil {
			return err
		}
		visit(run)
	}
	return rows.Err()
}
