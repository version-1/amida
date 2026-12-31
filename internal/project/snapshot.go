package project

import (
	"context"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/workflow"
)

// Snapshot reads the selected Instance without writing a Run.
func (s Service) Snapshot(ctx context.Context, id uuid.UUID, name string) (*workflow.Snapshot, error) {
	return workflow.Freeze(name, func(name string) (string, error) {
		f, err := s.ReadFile(ctx, id, name)
		return f.Content, err
	})
}
