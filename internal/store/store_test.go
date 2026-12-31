package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/version-1/amida/migrations"
)

func openStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func projectID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func checkValue(t *testing.T, s *Store, query, want string) {
	t.Helper()
	var got string
	if err := s.db.QueryRowContext(t.Context(), query).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("%s = %q, want %q", query, got, want)
	}
}

func TestOpenAndReapply(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "home ?#%", ".amida")
	path := t.TempDir()
	var want Instance
	t.Run("first boot", func(t *testing.T) {
		s := openStore(t, dir)
		if _, err := os.Stat(filepath.Join(dir, "amida.db")); err != nil {
			t.Fatal(err)
		}
		checkValue(t, s, "PRAGMA journal_mode", "wal")
		var err error
		want, err = s.Register(t.Context(), projectID(t), path)
		if err != nil {
			t.Fatal(err)
		}
	})
	s := openStore(t, dir)
	checkValue(t, s, "PRAGMA journal_mode", "wal")
	checkValue(t, s, "SELECT count(*) FROM goose_db_version WHERE version_id=1 AND is_applied=1", "1")
	got, err := s.InstanceByPath(t.Context(), path)
	if err != nil || got != want {
		t.Fatalf("after restart: %+v, %v, want %+v", got, err, want)
	}
}

func TestRegistration(t *testing.T) {
	s := openStore(t, t.TempDir())
	ctx := t.Context()
	project := projectID(t)
	path := t.TempDir()
	first, err := s.Register(ctx, project, path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Register(ctx, project, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if first.ID.Version() != 7 || second.ID.Version() != 7 || first.ID == second.ID || first.ProjectID != project || second.ProjectID != project {
		t.Fatalf("unexpected instances: %+v, %+v", first, second)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	for _, duplicate := range []string{path, alias} {
		if _, err := s.Register(ctx, projectID(t), duplicate); err == nil {
			t.Fatalf("accepted duplicate %s", duplicate)
		}
	}
	if _, err := s.Register(ctx, uuid.New(), t.TempDir()); err == nil {
		t.Fatal("accepted UUID v4")
	}
	checkValue(t, s, "SELECT count(*) FROM projects", "1")
	checkValue(t, s, "SELECT count(*) FROM instances", "2")
	s.db.SetMaxIdleConns(0)
	checkValue(t, s, "PRAGMA foreign_keys", "1")
	if _, err := s.db.ExecContext(ctx, "INSERT INTO instances (id, project_id, path) VALUES (?, ?, ?)", projectID(t).String(), projectID(t).String(), t.TempDir()); err == nil {
		t.Fatal("accepted orphan instance")
	}
}

func TestDirectoryAliases(t *testing.T) {
	s := openStore(t, t.TempDir())
	root := t.TempDir()
	path := filepath.Join(root, "work")
	child := filepath.Join(path, "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(child, link); err != nil {
		t.Fatal(err)
	}
	want, err := s.Register(t.Context(), projectID(t), link+string(os.PathSeparator)+"..")
	if err != nil {
		t.Fatal(err)
	}
	upper := filepath.Join(root, "WORK")
	if err := os.Mkdir(upper, 0700); err == nil {
		if _, err := s.Register(t.Context(), projectID(t), upper); err != nil {
			t.Fatal(err)
		}
	} else if !os.IsExist(err) {
		t.Fatal(err)
	} else if _, err := s.Register(t.Context(), projectID(t), upper); err == nil {
		t.Fatal("accepted case alias")
	} else {
		got, err := s.InstanceByPath(t.Context(), upper)
		if err != nil || got != want {
			t.Fatalf("case alias: %+v, %v, want %+v", got, err, want)
		}
	}
	got, err := s.InstanceByPath(t.Context(), path)
	if err != nil || got != want {
		t.Fatalf("link parent: %+v, %v, want %+v", got, err, want)
	}
}

func TestFailedMigrationRollsBack(t *testing.T) {
	dir, path := t.TempDir(), t.TempDir()
	var want Instance
	t.Run("seed", func(t *testing.T) {
		s := openStore(t, dir)
		var err error
		want, err = s.Register(t.Context(), projectID(t), path)
		if err != nil {
			t.Fatal(err)
		}
	})
	files := fstest.MapFS{}
	entries, err := migrations.Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := migrations.Files.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = &fstest.MapFile{Data: data}
	}
	files["99999999999999_fail.sql"] = &fstest.MapFile{Data: []byte(`-- +goose Up
CREATE TABLE partial_change (id INTEGER);
DELETE FROM instances;
INSERT INTO missing_table VALUES (1);
`)}
	s, err := open(t.Context(), dir, files)
	if err == nil {
		_ = s.Close()
		t.Fatal("broken migration succeeded")
	}
	if !strings.Contains(err.Error(), "missing_table") {
		t.Fatal(err)
	}
	s = openStore(t, dir)
	checkValue(t, s, "SELECT count(*) FROM sqlite_master WHERE name='partial_change'", "0")
	checkValue(t, s, "SELECT count(*) FROM goose_db_version WHERE version_id=99999999999999", "0")
	got, err := s.InstanceByPath(t.Context(), path)
	if err != nil || got != want {
		t.Fatalf("after rollback: %+v, %v, want %+v", got, err, want)
	}
}
