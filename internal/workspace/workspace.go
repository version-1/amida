// Package workspace manages mutable directories for workflow runs.
package workspace

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// Workspace references a run root or an isolated copy.
type Workspace struct {
	runDir, path string
	forkID       string
	parent       *Workspace
}

// Create reserves a fresh run in the daemon-owned workspaces directory.
// Only Path() is exposed to nodes.
func Create(base, instanceID, runID string) (Workspace, error) {
	for _, id := range []string{instanceID, runID} {
		if !filepath.IsLocal(id) || id == "." || filepath.Base(id) != id {
			return Workspace{}, fmt.Errorf("invalid workspace ID %q", id)
		}
	}
	base, err := filepath.Abs(base)
	if err != nil {
		return Workspace{}, err
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return Workspace{}, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return Workspace{}, err
	}
	defer func() { _ = root.Close() }()
	if err := root.Mkdir(instanceID, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return Workspace{}, err
	}
	info, err := root.Lstat(instanceID)
	if err != nil {
		return Workspace{}, err
	}
	if !info.IsDir() {
		return Workspace{}, fmt.Errorf("invalid instance directory %q", instanceID)
	}
	run := filepath.Join(instanceID, runID)
	if err := root.Mkdir(run, 0700); err != nil {
		return Workspace{}, err
	}
	if err := root.Mkdir(filepath.Join(run, "root"), 0700); err != nil {
		return Workspace{}, errors.Join(err, root.Remove(run))
	}
	return Workspace{runDir: filepath.Join(base, run), path: filepath.Join(base, run, "root")}, nil
}

func (w Workspace) Path() string { return w.path }

// Child inherits the caller's workspace unless isolation is requested.
func (w Workspace) Child(isolated bool) (Workspace, error) {
	if !isolated {
		return w, nil
	}
	paths, err := w.copies(1, copyTree)
	if err != nil {
		return Workspace{}, err
	}
	w.path = paths[0]
	return w, nil
}

// Fork uses the matched edge count, independent of execution slots.
// Keep the source quiescent until the snapshot is prepared.
func (w Workspace) Fork(id string, matched int) ([]Workspace, error) {
	switch {
	case matched < 0:
		return nil, fmt.Errorf("negative matched edge count: %d", matched)
	case matched == 0:
		return nil, nil
	case matched == 1:
		return []Workspace{w}, nil
	case id == "":
		return nil, errors.New("missing fork ID")
	}
	paths, err := w.copies(matched, copyTree)
	if err != nil {
		return nil, err
	}
	branches := make([]Workspace, matched)
	for i, path := range paths {
		branches[i] = Workspace{runDir: w.runDir, path: path, forkID: id, parent: &w}
	}
	return branches, nil
}

// Join returns the source of a runtime fork without merging or removing
// any files. Other branches can continue running.
func (w Workspace) Join(id string) (Workspace, error) {
	for ; w.parent != nil; w = *w.parent {
		if w.forkID == id {
			return *w.parent, nil
		}
	}
	return Workspace{}, fmt.Errorf("unknown fork %q", id)
}

// Publish the group with one rename. Only the first copy reads the parent.
func (w Workspace) copies(count int, copyDir func(string, string) error) ([]string, error) {
	if w.runDir == "" {
		return nil, errors.New("uninitialized workspace")
	}
	stage, err := os.MkdirTemp(w.runDir, ".pending-")
	if err != nil {
		return nil, err
	}
	final := filepath.Join(w.runDir, "group-"+rand.Text())
	paths := make([]string, count)
	source := w.path
	for i := range paths {
		name := strconv.Itoa(i)
		dest := filepath.Join(stage, name)
		if err := copyDir(source, dest); err != nil {
			return nil, errors.Join(fmt.Errorf("copy workspace %d: %w", i, err), os.RemoveAll(stage))
		}
		if i == 0 {
			source = dest
		}
		paths[i] = filepath.Join(final, name)
	}
	if err := os.Rename(stage, final); err != nil {
		return nil, errors.Join(err, os.RemoveAll(stage))
	}
	return paths, nil
}

func copyTree(source, dest string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("invalid workspace directory %q", source)
	}
	src, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	if err := os.CopyFS(dest, src.FS()); err != nil {
		return err
	}

	// CopyFS preserves links. Resolve each in the completed copy, where
	// os.Root rejects absolute links and chains that leave the workspace.
	dst, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer func() { _ = dst.Close() }()
	return fs.WalkDir(dst.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Type()&fs.ModeSymlink == 0 {
			return err
		}
		_, err = dst.Stat(filepath.FromSlash(path))
		return err
	})
}
