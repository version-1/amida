package project

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

var ErrManifest = errors.New("invalid project manifest or directory")

const manifest = ".amida/project.yaml"

func canonical(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", ErrManifest
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", ErrManifest
	}
	return filepath.Abs(path)
}

func create(path string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return ErrManifest
	}
	defer func() { _ = root.Close() }()
	if err = root.Mkdir(".amida", 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	f, err := root.OpenFile(manifest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = f.WriteString("id: " + id.String() + "\n")
	return errors.Join(err, f.Close())
}

func read(path string) (uuid.UUID, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return uuid.Nil, ErrManifest
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(manifest)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
		return uuid.Nil, ErrManifest
	}
	file, err := root.Open(manifest)
	if err != nil {
		return uuid.Nil, ErrManifest
	}
	defer func() { _ = file.Close() }()
	dec := yaml.NewDecoder(io.LimitReader(file, 65537))
	dec.KnownFields(true)
	var doc struct {
		ID string `yaml:"id"`
	}
	if dec.Decode(&doc) != nil || dec.Decode(new(any)) != io.EOF {
		return uuid.Nil, ErrManifest
	}
	id, err := uuid.Parse(doc.ID)
	if err != nil || id.String() != doc.ID || id.Version() != 7 || id.Variant() != uuid.RFC4122 {
		return uuid.Nil, ErrManifest
	}
	return id, nil
}
