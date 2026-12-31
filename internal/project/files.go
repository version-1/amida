package project

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/workflow"
)

var (
	ErrFile     = errors.New("invalid project file")
	ErrConflict = errors.New("project file changed")
	saves       sync.Mutex
)

type File struct{ Content, Version string }
type Entry struct{ Path, Kind string }

func file(content string) File {
	return File{content, fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}
}

func (s Service) files(ctx context.Context, id uuid.UUID) (*os.Root, error) {
	p, err := s.current(ctx, id)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(p.Path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return directory(root, ".amida")
}

// Pin each directory and reject aliases, even between editable trees.
func directory(root *os.Root, name string) (*os.Root, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrFile
	}
	child, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	actual, err := child.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		_ = child.Close()
		return nil, ErrFile
	}
	return child, nil
}

func (s Service) ListFiles(ctx context.Context, id uuid.UUID) ([]Entry, error) {
	root, err := s.files(ctx, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	var entries []Entry
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if d.IsDir() && (strings.HasPrefix(d.Name(), ".") || (!strings.Contains(name, "/") && name != "graphs" && name != "workflows")) {
			return fs.SkipDir
		}
		if kind := workflow.FileKind(name); kind != "" && d.Type().IsRegular() {
			entries = append(entries, Entry{name, kind})
		}
		return ctx.Err()
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

func (s Service) parent(ctx context.Context, id uuid.UUID, name string, create bool) (*os.Root, error) {
	if workflow.FileKind(name) == "" {
		return nil, ErrFile
	}
	root, err := s.files(ctx, id)
	if err != nil {
		return nil, err
	}
	for part := range strings.SplitSeq(path.Dir(name), "/") {
		if create {
			if err := root.Mkdir(part, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
				_ = root.Close()
				return nil, err
			}
		}
		next, err := directory(root, part)
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

const MaxFileBytes = 4 << 20

func readFile(root *os.Root, name string) (File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return File{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxFileBytes {
		return File{}, ErrFile
	}
	f, err := root.Open(name)
	if err != nil {
		return File{}, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return File{}, err
	}
	if len(data) > MaxFileBytes || !utf8.Valid(data) {
		return File{}, ErrFile
	}
	return file(string(data)), nil
}

func (s Service) ReadFile(ctx context.Context, id uuid.UUID, name string) (File, error) {
	root, err := s.parent(ctx, id, name, false)
	if err != nil {
		return File{}, err
	}
	defer func() { _ = root.Close() }()
	return readFile(root, path.Base(name))
}

// SaveFile uses an empty base only for exclusive creation.
func (s Service) SaveFile(ctx context.Context, id uuid.UUID, name, content, base string) (File, error) {
	if len(content) > MaxFileBytes || !utf8.ValidString(content) {
		return File{}, ErrFile
	}
	root, err := s.parent(ctx, id, name, base == "")
	if err != nil {
		if base != "" && errors.Is(err, fs.ErrNotExist) {
			return File{}, ErrConflict
		}
		return File{}, err
	}
	defer func() { _ = root.Close() }()
	next := file(content)
	err = save(ctx, root, path.Base(name), base, strings.NewReader(content))
	if err != nil {
		return File{}, err
	}
	return next, nil
}

func save(ctx context.Context, root *os.Root, name, base string, src io.Reader) error {
	tmp := ".save-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	_, err = io.Copy(f, src)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}

	// Serialize only the final comparison and publication across API requests.
	saves.Lock()
	defer saves.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if base == "" {
		err := root.Link(tmp, name)
		if errors.Is(err, fs.ErrExist) {
			return ErrConflict
		}
		return err
	}
	old, err := readFile(root, name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && old.Version != base) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	return root.Rename(tmp, name)
}
