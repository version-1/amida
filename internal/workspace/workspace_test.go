package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func create(t *testing.T, base, instance, run string) Workspace {
	t.Helper()
	w, err := Create(base, instance, run)
	check(t, err)
	return w
}

func write(t *testing.T, w Workspace, name, value string) {
	t.Helper()
	check(t, os.WriteFile(filepath.Join(w.Path(), name), []byte(value), 0700))
}

func expect(t *testing.T, w Workspace, name, value string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(w.Path(), name))
	check(t, err)
	if string(data) != value {
		t.Fatalf("%s/%s = %q, want %q", w.Path(), name, data, value)
	}
}

func TestRunRoots(t *testing.T) {
	base := filepath.Join(t.TempDir(), "workspaces")
	root := create(t, base, "one", "run")
	write(t, root, "file", "original")
	for _, other := range []Workspace{create(t, base, "two", "run"), create(t, base, "one", "next")} {
		if _, err := os.Stat(filepath.Join(other.Path(), "file")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("expected empty workspace, got %v", err)
		}
	}
	if _, err := Create(base, "one", "run"); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("duplicate run: %v", err)
	}
	expect(t, root, "file", "original")
	for _, id := range []string{"", ".", "..", "../other", "a/b", "/outside"} {
		if _, err := Create(base, id, "new"); err == nil {
			t.Errorf("accepted instance %q", id)
		}
		if _, err := Create(base, "one", id); err == nil {
			t.Errorf("accepted run %q", id)
		}
	}
	check(t, os.Symlink("one", filepath.Join(base, "alias")))
	if _, err := Create(base, "alias", "new"); err == nil {
		t.Fatal("followed instance alias")
	}
}

func TestChildAndMatchedEdges(t *testing.T) {
	w := create(t, t.TempDir(), "instance", "run")
	child, err := w.Child(false)
	check(t, err)
	write(t, child, "file", "generated")
	expect(t, w, "file", "generated")
	isolated, err := w.Child(true)
	check(t, err)
	expect(t, isolated, "file", "generated")
	write(t, isolated, "file", "private")
	expect(t, w, "file", "generated")
	none, err := w.Fork("", 0)
	check(t, err)
	if len(none) != 0 {
		t.Fatal("unexpected paths")
	}
	one, err := w.Fork("", 1)
	check(t, err)
	if len(one) != 1 || one[0] != w {
		t.Fatal("one path should inherit")
	}
}

func TestNestedJoin(t *testing.T) {
	root := create(t, t.TempDir(), "instance", "run")
	check(t, os.Mkdir(filepath.Join(root.Path(), "dir"), 0700))
	write(t, root, "dir/file", "root")
	check(t, os.Symlink("dir/file", filepath.Join(root.Path(), "link")))
	outer, err := root.Fork("outer", 2)
	check(t, err)
	if len(outer) != 2 {
		t.Fatalf("got %d paths", len(outer))
	}
	write(t, outer[0], "link", "left")
	expect(t, outer[0], "dir/file", "left")
	expect(t, root, "dir/file", "root")
	expect(t, outer[1], "dir/file", "root")
	inner, err := outer[0].Fork("inner", 2)
	check(t, err)
	write(t, inner[0], "dir/file", "inner")
	expect(t, inner[1], "link", "left")
	left, err := inner[0].Join("inner")
	check(t, err)
	if left != outer[0] {
		t.Fatal("wrong inner parent")
	}
	expect(t, left, "link", "left")
	for _, w := range []Workspace{left, inner[1], outer[1]} {
		joined, err := w.Join("outer")
		check(t, err)
		if joined != root {
			t.Fatal("wrong outer parent")
		}
		expect(t, joined, "link", "root")
	}
	if _, err := outer[1].Join("inner"); err == nil {
		t.Fatal("joined unrelated fork")
	}
	write(t, outer[1], "link", "late")
	expect(t, root, "link", "root")
	expect(t, inner[0], "link", "inner")
}

func onlyRoot(t *testing.T, w Workspace) {
	t.Helper()
	entries, err := os.ReadDir(w.runDir)
	check(t, err)
	if len(entries) != 1 || entries[0].Name() != "root" {
		t.Fatalf("unexpected run entries: %v", entries)
	}
}

func TestEscapingLinks(t *testing.T) {
	for _, kind := range []string{"absolute", "relative", "reentry", "chain"} {
		t.Run(kind, func(t *testing.T) {
			w := create(t, t.TempDir(), "instance", "run")
			write(t, w, "file", "original")
			target := "../root/file"
			switch kind {
			case "absolute":
				target = filepath.Join(w.Path(), "file")
			case "reentry":
				// The first staged copy is named 0. The target exists, but
				// reaching it requires leaving the copy and entering it again.
				target = "../0/file"
			case "chain":
				check(t, os.Symlink("../root", filepath.Join(w.Path(), "alias")))
				target = "alias/file"
			}
			check(t, os.Symlink(target, filepath.Join(w.Path(), "link")))
			if paths, err := w.Fork("fork", 2); err == nil || paths != nil {
				t.Fatalf("paths=%v err=%v", paths, err)
			}
			onlyRoot(t, w)
			expect(t, w, "file", "original")
		})
	}
}

func TestCopyFailureBeforePublication(t *testing.T) {
	w := create(t, t.TempDir(), "instance", "run")
	write(t, w, "file", "original")
	failure := errors.New("interrupted copy")
	calls := 0
	paths, err := w.copies(3, func(src, dest string) error {
		calls++
		if calls == 1 {
			check(t, copyTree(src, dest))
			write(t, w, "file", "changed")
			return nil
		}
		expect(t, Workspace{path: src}, "file", "original")
		check(t, os.Mkdir(dest, 0700))
		check(t, os.WriteFile(filepath.Join(dest, "partial"), nil, 0600))
		entries, err := os.ReadDir(w.runDir)
		check(t, err)
		for _, entry := range entries {
			if entry.Name() != "root" && !strings.HasPrefix(entry.Name(), ".pending-") {
				t.Fatalf("published early: %s", entry.Name())
			}
		}
		return failure
	})
	if calls != 2 || paths != nil || !errors.Is(err, failure) {
		t.Fatalf("calls=%d paths=%v err=%v", calls, paths, err)
	}
	onlyRoot(t, w)
	expect(t, w, "file", "changed")
}
