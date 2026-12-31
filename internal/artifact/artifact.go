// Package artifact stores immutable files separately from mutable workspaces.
package artifact

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workspace"
)

type Service struct {
	db   *store.Store
	base string
}

func New(db *store.Store) *Service {
	return &Service{db, db.DataDir()}
}

// Output is supplied by the scheduler from a validated output declaration.
type Output struct {
	store.RunKey
	NodeRunID, Path, MediaType string
	Inputs                     []uuid.UUID
}

// ErrUnsafe indicates an invalid or inaccessible workspace file.
var ErrUnsafe = errors.New("unsafe artifact path")

// Descend from the trusted daemon directory, including for workspace roots.
func (s *Service) directory(path string, create bool) (*os.Root, error) {
	root, err := os.OpenRoot(s.base)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if create {
			if err := root.Mkdir(part, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
				_ = root.Close()
				return nil, err
			}
		}
		info, err := root.Lstat(part)
		if err != nil || !info.IsDir() {
			_ = root.Close()
			return nil, ErrUnsafe
		}
		child, err := root.OpenRoot(part)
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		root = child
	}
	return root, nil
}

func (s *Service) work(key store.RunKey, w workspace.Workspace) (*os.Root, error) {
	run := filepath.Join("workspaces", key.InstanceID.String(), key.RunID.String())
	rel, err := filepath.Rel(filepath.Join(s.base, run), w.Path())
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return nil, ErrUnsafe
	}
	return s.directory(filepath.Join(run, rel), false)
}

// Reject directory aliases too: an in-workspace link could select undeclared files.
func validPath(root *os.Root, path string) bool {
	if !fs.ValidPath(path) || path == "." {
		return false
	}
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

func regular(root *os.Root, path string) (*os.File, error) {
	if !validPath(root, path) {
		return nil, ErrUnsafe
	}
	before, err := root.Lstat(path)
	if err != nil || !before.Mode().IsRegular() {
		return nil, ErrUnsafe
	}
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) || after.Sys().(*syscall.Stat_t).Nlink != 1 {
		_ = f.Close()
		return nil, ErrUnsafe
	}
	return f, nil
}

func copyNew(root *os.Root, path string, src io.Reader, mode fs.FileMode) (int64, error) {
	if !validPath(root, path) {
		return 0, ErrUnsafe
	}
	f, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, src)
	if err == nil {
		err = f.Sync()
	}
	return n, errors.Join(err, f.Close())
}

func (s *Service) Register(ctx context.Context, w workspace.Workspace, out Output) (store.Artifact, error) {
	files, err := s.RegisterBatch(ctx, w, []Output{out})
	if err != nil {
		return store.Artifact{}, err
	}
	return files[0], nil
}

// RegisterBatch seals every file before making any of them visible.
func (s *Service) RegisterBatch(ctx context.Context, w workspace.Workspace, outputs []Output) ([]store.Artifact, error) {
	if len(outputs) == 0 {
		return nil, ctx.Err()
	}
	// Reject invalid batches before creating immutable copies. seal opens
	// each source securely again in case the workspace changed meanwhile.
	if len(outputs) > 1 {
		for _, out := range outputs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			src, err := s.source(w, out)
			if err != nil {
				return nil, err
			}
			if err = src.Close(); err != nil {
				return nil, err
			}
		}
	}
	files := make([]store.Artifact, 0, len(outputs))
	for _, out := range outputs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a, err := s.seal(w, out)
		if err != nil {
			return nil, err
		}
		files = append(files, a)
	}
	if err := s.db.RecordArtifacts(ctx, files); err != nil {
		return nil, err
	}
	return files, nil
}

func (s *Service) source(w workspace.Workspace, out Output) (*os.File, error) {
	if media, _, err := mime.ParseMediaType(out.MediaType); err != nil || !strings.Contains(media, "/") {
		return nil, ErrUnsafe
	}
	work, err := s.work(out.RunKey, w)
	if err != nil {
		return nil, err
	}
	defer func() { _ = work.Close() }()
	return regular(work, out.Path)
}

func (s *Service) seal(w workspace.Workspace, out Output) (store.Artifact, error) {
	var zero store.Artifact
	src, err := s.source(w, out)
	if err != nil {
		return zero, err
	}
	defer func() { _ = src.Close() }()
	id, err := uuid.NewRandom()
	if err != nil {
		return zero, err
	}
	parent, err := s.directory(filepath.Join("artifacts", out.InstanceID.String()), true)
	if err != nil {
		return zero, err
	}
	defer func() { _ = parent.Close() }()
	if err = parent.Mkdir(id.String(), 0700); err != nil {
		return zero, err
	}
	size, err := copyNew(parent, filepath.Join(id.String(), "content"), src, 0400)
	if err != nil {
		return zero, err
	}
	a := store.Artifact{
		ID: id, RunKey: out.RunKey, NodeRunID: out.NodeRunID,
		Name: filepath.Base(out.Path), MediaType: out.MediaType, Size: size,
		Inputs: append([]uuid.UUID{}, out.Inputs...),
	}
	return a, nil
}

func (s *Service) List(ctx context.Context, instance uuid.UUID) ([]store.Artifact, error) {
	return s.db.Artifacts(ctx, instance)
}

func (s *Service) Get(ctx context.Context, instance, id uuid.UUID) (store.Artifact, error) {
	return s.db.Artifact(ctx, instance, id)
}

func (s *Service) Open(ctx context.Context, instance, id uuid.UUID) (io.ReadCloser, error) {
	a, err := s.Get(ctx, instance, id)
	if err != nil {
		return nil, err
	}
	root, err := s.directory(filepath.Join("artifacts", instance.String(), id.String()), false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	file, err := regular(root, "content")
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || info.Size() != a.Size {
		_ = file.Close()
		return nil, ErrUnsafe
	}
	return file, nil
}

func (s *Service) Copy(ctx context.Context, key store.RunKey, id uuid.UUID, w workspace.Workspace, path string) error {
	file, err := s.Open(ctx, key.InstanceID, id)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	work, err := s.work(key, w)
	if err != nil {
		return err
	}
	defer func() { _ = work.Close() }()
	_, err = copyNew(work, path, file, 0600)
	return err
}

// Unreferenced reports interrupted writes during recovery, without deleting data.
func (s *Service) Unreferenced(ctx context.Context, instance uuid.UUID) ([]uuid.UUID, error) {
	root, err := s.directory(filepath.Join("artifacts", instance.String()), true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	all, err := s.List(ctx, instance)
	if err != nil {
		return nil, err
	}
	known := map[uuid.UUID]bool{}
	for _, a := range all {
		known[a.ID] = true
	}
	var ids []uuid.UUID
	for _, e := range entries {
		id, err := uuid.Parse(e.Name())
		if e.IsDir() && err == nil && id.String() == e.Name() && !known[id] {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
