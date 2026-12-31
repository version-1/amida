package workspace

import (
	"errors"
	"os"
	"path/filepath"
)

func Reopen(dir, path string) (Workspace, error) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || !filepath.IsLocal(rel) {
		return Workspace{}, errors.New("invalid workspace")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return Workspace{}, errors.New("missing workspace")
	}
	return Workspace{runDir: dir, path: path}, nil
}
