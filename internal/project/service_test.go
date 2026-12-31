package project

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/store"
)

func service(t *testing.T, home string) Service {
	t.Helper()
	db, err := store.Open(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { check(t, db.Close()) })
	return Service{Store: db}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func writeManifest(t *testing.T, dir string, data []byte) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Join(dir, ".amida"), 0755))
	check(t, os.WriteFile(filepath.Join(dir, manifest), data, 0644))
}

func TestLocalInstances(t *testing.T) {
	ctx := t.Context()
	home, dir, copyDir := t.TempDir(), t.TempDir(), t.TempDir()
	var first, second store.Profile
	t.Run("register", func(t *testing.T) {
		s := service(t, home)
		a, err := s.Create(ctx, dir)
		check(t, err)
		if _, err = s.Create(ctx, dir); !errors.Is(err, ErrChanged) {
			t.Fatalf("overwrite: %v", err)
		}
		if _, err = s.ForExecution(ctx, a.ID); !errors.Is(err, ErrUntrusted) {
			t.Fatalf("new instance: %v", err)
		}
		_, err = s.Settings(ctx, a.ID, "example", "high")
		check(t, err)
		first, err = s.Trust(ctx, a.ID, true)
		check(t, err)
		alias := filepath.Join(t.TempDir(), "link")
		check(t, os.Symlink(dir, alias))
		for _, path := range []string{dir, alias} {
			got, err := s.Register(ctx, path)
			check(t, err)
			if got != first {
				t.Fatalf("registration changed: %+v", got)
			}
		}
		data, err := os.ReadFile(filepath.Join(dir, manifest))
		check(t, err)
		writeManifest(t, copyDir, data)
		second, err = s.Register(ctx, copyDir)
		check(t, err)
		if second.ProjectID != first.ProjectID || second.ID == first.ID || second.Trusted || second.Model != "" || second.Effort != "" {
			t.Fatalf("copy inherited local state: %+v", second)
		}
		if _, err = s.ForExecution(ctx, second.ID); !errors.Is(err, ErrUntrusted) {
			t.Fatalf("identical content: %v", err)
		}
		list, err := s.Store.Recent(ctx)
		check(t, err)
		if len(list) != 2 || list[0] != second {
			t.Fatalf("recent: %+v", list)
		}
	})
	s := service(t, home)
	a, err := s.ForExecution(ctx, first.ID)
	check(t, err)
	if a != first || a.Model != "example" || a.Effort != "high" {
		t.Fatalf("lost settings: %+v", a)
	}
	_, err = s.Reopen(ctx, a.ID)
	check(t, err)
	list, err := s.Store.Recent(ctx)
	check(t, err)
	if len(list) != 2 || list[0] != first || list[1] != second {
		t.Fatalf("reopened: %+v", list)
	}
	_, err = s.Trust(ctx, a.ID, false)
	check(t, err)
	if _, err = s.ForExecution(ctx, a.ID); !errors.Is(err, ErrUntrusted) {
		t.Fatal(err)
	}
	check(t, os.Remove(filepath.Join(dir, manifest)))
	if _, err = s.Create(ctx, dir); !errors.Is(err, ErrChanged) {
		t.Fatalf("replaced missing identity: %v", err)
	}
	if _, err = os.Stat(filepath.Join(dir, manifest)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected manifest: %v", err)
	}
}

func TestManifestValidation(t *testing.T) {
	ctx := t.Context()
	s := service(t, t.TempDir())
	dir := t.TempDir()
	a, err := s.Create(ctx, dir)
	check(t, err)
	_, err = s.Trust(ctx, a.ID, true)
	check(t, err)
	other, err := uuid.NewV7()
	check(t, err)
	valid := "id: " + other.String() + "\n"
	for _, data := range []string{"id: [", "{}", "id: " + uuid.NewString(), valid + "extra: true", valid + valid, valid + "---\n{}"} {
		path := t.TempDir()
		writeManifest(t, path, []byte(data))
		if _, err = s.Register(ctx, path); !errors.Is(err, ErrManifest) {
			t.Fatalf("accepted %q: %v", data, err)
		}
	}
	writeManifest(t, dir, []byte(valid))
	if _, err = s.Register(ctx, dir); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	if _, err = s.ForExecution(ctx, a.ID); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	if _, err = s.Trust(ctx, a.ID, true); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	_, err = s.Trust(ctx, a.ID, false)
	check(t, err)
	outside := t.TempDir()
	check(t, os.Symlink(dir, filepath.Join(outside, ".amida")))
	if _, err = s.Create(ctx, outside); err == nil {
		t.Fatal("wrote outside directory")
	}
}
