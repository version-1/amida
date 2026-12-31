package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store/internal/db"
)

type Instance struct {
	ID        uuid.UUID
	ProjectID uuid.UUID
	Path      string
}

func directory(path string) (string, error) {
	if path == "" {
		return "", errors.New("empty instance path")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("instance path must be a directory")
	}
	return resolved, nil
}

// Filesystems may resolve different spellings to the same directory.
// Keep the stored spelling without folding distinct case-sensitive paths.
func registeredPath(ctx context.Context, q *db.Queries, path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	paths, err := q.InstancePaths(ctx)
	if err != nil {
		return "", err
	}
	for _, existing := range paths {
		if existing == path {
			return existing, nil
		}
		if other, err := os.Stat(existing); err == nil && os.SameFile(info, other) {
			return existing, nil
		}
	}
	return "", sql.ErrNoRows
}

// Register links a shared Project ID to a new local Instance.
func (s *Store) Register(ctx context.Context, projectID uuid.UUID, path string) (Instance, error) {
	if projectID.Version() != 7 || projectID.Variant() != uuid.RFC4122 {
		return Instance{}, errors.New("project ID must be UUID v7")
	}
	path, err := directory(path)
	if err != nil {
		return Instance{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Instance{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Instance{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := db.New(tx)
	if err := q.EnsureProject(ctx, projectID.String()); err != nil {
		return Instance{}, err
	}
	// Check aliases after acquiring the SQLite write lock.
	if _, err := registeredPath(ctx, q, path); err == nil {
		return Instance{}, errors.New("instance directory already registered")
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Instance{}, err
	}
	if err := q.InsertInstance(ctx, db.InsertInstanceParams{ID: id.String(), ProjectID: projectID.String(), Path: path}); err != nil {
		return Instance{}, err
	}
	if err := tx.Commit(); err != nil {
		return Instance{}, err
	}
	return Instance{ID: id, ProjectID: projectID, Path: path}, nil
}

func (s *Store) InstanceByPath(ctx context.Context, path string) (Instance, error) {
	path, err := directory(path)
	if err != nil {
		return Instance{}, err
	}
	q := db.New(s.db)
	row, err := q.InstanceByPath(ctx, path)
	if errors.Is(err, sql.ErrNoRows) {
		var existing string
		existing, err = registeredPath(ctx, q, path)
		if err != nil {
			return Instance{}, err
		}
		row, err = q.InstanceByPath(ctx, existing)
	}
	if err != nil {
		return Instance{}, err
	}
	id, err := uuid.Parse(row.ID)
	if err != nil {
		return Instance{}, err
	}
	projectID, err := uuid.Parse(row.ProjectID)
	if err != nil {
		return Instance{}, err
	}
	return Instance{ID: id, ProjectID: projectID, Path: row.Path}, nil
}
