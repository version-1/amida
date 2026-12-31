package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store/internal/db"
)

type Profile struct {
	Instance
	Trusted       bool
	Model, Effort string
}

func profile(row db.Instance, err error) (Profile, error) {
	if err != nil {
		return Profile{}, err
	}
	id, err := uuid.Parse(row.ID)
	if err != nil {
		return Profile{}, err
	}
	pid, err := uuid.Parse(row.ProjectID)
	if err != nil {
		return Profile{}, err
	}
	return Profile{Instance: Instance{id, pid, row.Path}, Trusted: row.Trusted == 1, Model: row.Model, Effort: row.Effort}, nil
}

func (s *Store) Recent(ctx context.Context) ([]Profile, error) {
	rows, err := db.New(s.db).RecentInstances(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]Profile, 0, len(rows))
	for _, row := range rows {
		p, err := profile(row, nil)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, nil
}

func (s *Store) Profile(ctx context.Context, id uuid.UUID) (Profile, error) {
	return profile(db.New(s.db).GetInstance(ctx, id.String()))
}

func (s *Store) MarkOpened(ctx context.Context, id uuid.UUID) (Profile, error) {
	return profile(db.New(s.db).OpenInstance(ctx, id.String()))
}

func (s *Store) Trust(ctx context.Context, id uuid.UUID, trusted bool) (Profile, error) {
	var value int64
	if trusted {
		value = 1
	}
	return profile(db.New(s.db).SetTrust(ctx, db.SetTrustParams{ID: id.String(), Trusted: value}))
}

func (s *Store) Defaults(ctx context.Context, id uuid.UUID, model, effort string) (Profile, error) {
	return profile(db.New(s.db).SetDefaults(ctx, db.SetDefaultsParams{ID: id.String(), Model: model, Effort: effort}))
}
