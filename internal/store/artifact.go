package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store/internal/db"
)

type Artifact struct {
	ID uuid.UUID
	RunKey
	NodeRunID, Name, MediaType string
	Size                       int64
	Inputs                     []uuid.UUID
}

// RecordArtifact commits provenance only after the caller has sealed the file.
func (s *Store) RecordArtifact(ctx context.Context, a Artifact) error {
	return s.RecordArtifacts(ctx, []Artifact{a})
}

// RecordArtifacts publishes all metadata and provenance in one transaction.
func (s *Store) RecordArtifacts(ctx context.Context, files []Artifact) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := db.New(tx)
	for _, a := range files {
		if err := recordArtifact(ctx, q, a); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func recordArtifact(ctx context.Context, q *db.Queries, a Artifact) error {
	run, err := q.ReadRun(ctx, db.ReadRunParams{InstanceID: a.InstanceID.String(), ID: a.RunID.String()})
	if err != nil {
		return err
	}
	var cp Checkpoint
	if err = json.Unmarshal([]byte(run.State), &cp); err != nil {
		return err
	}
	if _, ok := cp.State.Nodes[a.NodeRunID]; !ok || a.NodeRunID == "" {
		return errors.New("unknown node run")
	}
	if err = q.InsertArtifact(ctx, db.InsertArtifactParams{
		InstanceID: a.InstanceID.String(), ID: a.ID.String(), RunID: a.RunID.String(),
		NodeRunID: a.NodeRunID, Name: a.Name, MediaType: a.MediaType, Size: a.Size,
	}); err != nil {
		return err
	}
	for i, id := range a.Inputs {
		if err = q.InsertArtifactInput(ctx, db.InsertArtifactInputParams{
			InstanceID: a.InstanceID.String(), ArtifactID: a.ID.String(), Ordinal: int64(i), InputID: id.String(),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Artifact(ctx context.Context, instance, id uuid.UUID) (Artifact, error) {
	list, err := s.artifacts(ctx, instance, &id)
	if err != nil {
		return Artifact{}, err
	}
	if len(list) == 0 {
		return Artifact{}, sql.ErrNoRows
	}
	return list[0], nil
}

func (s *Store) Artifacts(ctx context.Context, instance uuid.UUID) ([]Artifact, error) {
	return s.artifacts(ctx, instance, nil)
}

func (s *Store) artifacts(ctx context.Context, instance uuid.UUID, id *uuid.UUID) ([]Artifact, error) {
	params := db.ArtifactHistoryParams{InstanceID: instance.String()}
	if id != nil {
		params.ArtifactID = id.String()
	}
	rows, err := db.New(s.db).ArtifactHistory(ctx, params)
	if err != nil {
		return nil, err
	}
	var result []Artifact
	for _, row := range rows {
		id, err := uuid.Parse(row.ID)
		if err != nil {
			return nil, err
		}
		if len(result) == 0 || result[len(result)-1].ID != id {
			run, err := uuid.Parse(row.RunID)
			if err != nil {
				return nil, err
			}
			result = append(result, Artifact{
				ID: id, RunKey: RunKey{InstanceID: instance, RunID: run},
				NodeRunID: row.NodeRunID, Name: row.Name, MediaType: row.MediaType, Size: row.Size, Inputs: []uuid.UUID{},
			})
		}
		if row.InputID.Valid {
			input, err := uuid.Parse(row.InputID.String)
			if err != nil {
				return nil, err
			}
			last := &result[len(result)-1]
			last.Inputs = append(last.Inputs, input)
		}
	}
	return result, nil
}
