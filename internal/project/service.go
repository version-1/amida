package project

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store"
)

var (
	ErrChanged   = errors.New("registered project identity changed")
	ErrUntrusted = errors.New("explicit instance trust required")
	ErrSettings  = errors.New("invalid model or reasoning effort")
)

type Service struct {
	Store   *store.Store
	Secrets *Secrets
}

func (s Service) Create(ctx context.Context, path string) (store.Profile, error) {
	dir, err := canonical(path)
	if err != nil {
		return store.Profile{}, err
	}
	// Never replace the identity of an already registered directory,
	// even if its manifest was removed.
	if _, err = s.Store.InstanceByPath(ctx, dir); err == nil {
		return store.Profile{}, ErrChanged
	} else if !errors.Is(err, sql.ErrNoRows) {
		return store.Profile{}, err
	}
	if err = create(dir); err != nil {
		return store.Profile{}, err
	}
	return s.Register(ctx, dir)
}

func (s Service) Register(ctx context.Context, path string) (store.Profile, error) {
	dir, err := canonical(path)
	if err != nil {
		return store.Profile{}, err
	}
	pid, err := read(dir)
	if err != nil {
		return store.Profile{}, err
	}
	instance, err := s.Store.InstanceByPath(ctx, dir)
	if errors.Is(err, sql.ErrNoRows) {
		instance, err = s.Store.Register(ctx, pid, dir)
		if err != nil {
			// Another request may have registered this path concurrently.
			existing, lookup := s.Store.InstanceByPath(ctx, dir)
			if lookup != nil {
				return store.Profile{}, err
			}
			instance = existing
		}
	} else if err != nil {
		return store.Profile{}, err
	}
	if instance.ProjectID != pid {
		return store.Profile{}, ErrChanged
	}
	return s.Reopen(ctx, instance.ID)
}

func (s Service) current(ctx context.Context, id uuid.UUID) (store.Profile, error) {
	p, err := s.Store.Profile(ctx, id)
	if err != nil {
		return store.Profile{}, err
	}
	path, err := canonical(p.Path)
	if err != nil || path != p.Path {
		return store.Profile{}, ErrChanged
	}
	pid, err := read(path)
	if err != nil || pid != p.ProjectID {
		return store.Profile{}, ErrChanged
	}
	return p, nil
}

func (s Service) Reopen(ctx context.Context, id uuid.UUID) (store.Profile, error) {
	if _, err := s.current(ctx, id); err != nil {
		return store.Profile{}, err
	}
	return s.Store.MarkOpened(ctx, id)
}

func (s Service) Trust(ctx context.Context, id uuid.UUID, trusted bool) (store.Profile, error) {
	// Revocation must remain possible even when the directory is missing.
	if trusted {
		if _, err := s.current(ctx, id); err != nil {
			return store.Profile{}, err
		}
	}
	return s.Store.Trust(ctx, id, trusted)
}

func (s Service) Settings(ctx context.Context, id uuid.UUID, model, effort string) (store.Profile, error) {
	if strings.TrimSpace(model) != model || strings.ContainsAny(model, "\r\n\x00") {
		return store.Profile{}, ErrSettings
	}
	switch effort {
	case "", "none", "minimal", "low", "medium", "high", "xhigh":
		return s.Store.Defaults(ctx, id, model, effort)
	default:
		return store.Profile{}, ErrSettings
	}
}

// ForExecution rechecks the selected instance regardless of definition hashes.
func (s Service) ForExecution(ctx context.Context, id uuid.UUID) (store.Profile, error) {
	p, err := s.current(ctx, id)
	if err != nil {
		return store.Profile{}, err
	}
	if !p.Trusted {
		return store.Profile{}, ErrUntrusted
	}
	return p, nil
}
