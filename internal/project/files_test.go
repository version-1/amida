package project

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestWorkflowExamplesRoundTrip(t *testing.T) {
	s := service(t, t.TempDir())
	p, err := s.Create(t.Context(), t.TempDir())
	check(t, err)
	for _, name := range []string{"review.yaml", "loop.json"} {
		data, err := os.ReadFile(filepath.Join("../../schemas/test", name))
		check(t, err)
		path := "workflows/" + name
		_, err = s.SaveFile(t.Context(), p.ID, path, string(data), "")
		check(t, err)
		got, err := s.ReadFile(t.Context(), p.ID, path)
		check(t, err)
		if got.Content != string(data) {
			t.Fatalf("%s changed during round trip", name)
		}
	}
}

func TestFiles(t *testing.T) {
	ctx := t.Context()
	s := service(t, t.TempDir())
	p, err := s.Create(ctx, t.TempDir())
	check(t, err)
	want := map[string]string{
		"workflows/main.yaml":            "workflow",
		"graphs/review/graph.json":       "graph",
		"graphs/review/prompts/a.md":     "markdown",
		"graphs/review/schemas/out.json": "schema",
	}
	for name := range want {
		f, err := s.SaveFile(ctx, p.ID, name, "初期\r\n", "")
		check(t, err)
		got, err := s.ReadFile(ctx, p.ID, name)
		check(t, err)
		if f != got || got.Content != "初期\r\n" || len(got.Version) != 64 {
			t.Fatal(got)
		}
		if _, err = s.SaveFile(ctx, p.ID, name, "duplicate", ""); !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	list, err := s.ListFiles(ctx, p.ID)
	check(t, err)
	for _, e := range list {
		if want[e.Path] != e.Kind {
			t.Fatal(e)
		}
		delete(want, e.Path)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}

	const name = "workflows/main.yaml"
	path := filepath.Join(p.Path, ".amida", name)
	f, err := s.ReadFile(ctx, p.ID, name)
	check(t, err)
	check(t, os.WriteFile(path, []byte("external"), 0600))
	if _, err = s.SaveFile(ctx, p.ID, name, "lost", f.Version); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	current, err := s.ReadFile(ctx, p.ID, name)
	check(t, err)
	if current.Content != "external" {
		t.Fatal(current)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, text := range []string{"a", "b"} {
		go func() {
			<-start
			_, err := s.SaveFile(ctx, p.ID, name, text, current.Version)
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, ErrConflict) {
		t.Fatal(a, b)
	}
	winner, err := s.ReadFile(ctx, p.ID, name)
	check(t, err)
	if winner.Content != "a" && winner.Content != "b" {
		t.Fatal(winner)
	}
	check(t, os.Remove(path))
	if _, err = s.SaveFile(ctx, p.ID, name, "revived", winner.Version); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestFileBoundary(t *testing.T) {
	ctx := t.Context()
	s := service(t, t.TempDir())
	p, err := s.Create(ctx, t.TempDir())
	check(t, err)
	outside := t.TempDir()
	target := filepath.Join(outside, "secret.md")
	check(t, os.WriteFile(target, []byte("private"), 0600))
	dir := filepath.Join(p.Path, ".amida", "graphs")
	check(t, os.Mkdir(dir, 0755))
	check(t, os.Symlink(outside, filepath.Join(dir, "escape")))
	check(t, os.Symlink(target, filepath.Join(dir, "link.md")))
	check(t, os.Symlink(outside, filepath.Join(p.Path, ".amida", "workflows")))
	for _, name := range []string{"graphs/escape/secret.md", "graphs/link.md", "workflows/secret.md", "graphs/../project.yaml", "project.yaml", target, "graphs/hidden.exe"} {
		if _, err = s.ReadFile(ctx, p.ID, name); err == nil {
			t.Fatal(name)
		}
		if _, err = s.SaveFile(ctx, p.ID, name, "overwrite", file("private").Version); err == nil {
			t.Fatal(name)
		}
	}
	if _, err = s.SaveFile(ctx, p.ID, "graphs/escape/new.md", "new", ""); err == nil {
		t.Fatal("escaped")
	}
	entries, err := s.ListFiles(ctx, p.ID)
	check(t, err)
	if len(entries) != 0 {
		t.Fatal(entries)
	}
	data, err := os.ReadFile(target)
	check(t, err)
	if string(data) != "private" {
		t.Fatal(string(data))
	}
	if _, err = os.Stat(filepath.Join(outside, "new.md")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestFailedSave(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	check(t, err)
	defer func() { check(t, root.Close()) }()
	check(t, root.WriteFile("original.md", []byte("old"), 0600))
	failure := errors.New("interrupted")
	src := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(failure))
	if err := save(t.Context(), root, "original.md", file("old").Version, src); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	data, err := root.ReadFile("original.md")
	check(t, err)
	entries, err := os.ReadDir(dir)
	check(t, err)
	if string(data) != "old" || len(entries) != 1 {
		t.Fatal(entries, string(data))
	}
}
