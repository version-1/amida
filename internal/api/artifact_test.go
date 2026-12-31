package api

import (
	"encoding/json"
	"github.com/version-1/amida/internal/project"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/version-1/amida/internal/artifact"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workspace"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setupArtifact(t *testing.T, db *store.Store, dir string) (workspace.Workspace, artifact.Output) {
	t.Helper()
	project, err := uuid.NewV7()
	check(t, err)
	inst, err := db.Register(t.Context(), project, t.TempDir())
	check(t, err)
	key := store.RunKey{InstanceID: inst.ID, RunID: uuid.New()}
	state := store.RunState{Status: "running", Nodes: map[string]store.NodeState{"node": {NodeID: "edit"}}}
	check(t, db.CreateRun(t.Context(), key, json.RawMessage(`{}`), state, store.Event{Kind: "start"}))
	w, err := workspace.Create(filepath.Join(dir, "workspaces"), inst.ID.String(), key.RunID.String())
	check(t, err)
	check(t, os.WriteFile(filepath.Join(w.Path(), "video"), []byte("A"), 0600))
	return w, artifact.Output{RunKey: key, NodeRunID: "node", Path: "video", MediaType: "video/mp4"}
}

func TestArtifactHistory(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	check(t, err)
	defer func() { _ = db.Close() }()
	s := artifact.New(db)
	w, out := setupArtifact(t, db, dir)
	other, foreign := setupArtifact(t, db, dir)
	a, err := s.Register(ctx, w, out)
	check(t, err)
	check(t, s.Copy(ctx, out.RunKey, a.ID, w, "copy"))
	if s.Copy(ctx, out.RunKey, a.ID, w, "copy") == nil {
		t.Fatal("overwrote existing copy")
	}
	check(t, os.WriteFile(filepath.Join(w.Path(), "copy"), []byte("BB"), 0600))
	check(t, os.Rename(filepath.Join(w.Path(), "copy"), filepath.Join(w.Path(), "video")))
	out.Inputs = []uuid.UUID{a.ID}
	b, err := s.Register(ctx, w, out)
	check(t, err)
	if a.ID == b.ID || a.Name != b.Name || b.Size != 2 {
		t.Fatal(a, b)
	}
	list, err := s.List(ctx, out.InstanceID)
	check(t, err)
	if !reflect.DeepEqual(list, []store.Artifact{a, b}) {
		t.Fatal(list)
	}
	file, err := s.Open(ctx, out.InstanceID, a.ID)
	check(t, err)
	data, err := io.ReadAll(file)
	check(t, err)
	check(t, file.Close())
	if string(data) != "A" {
		t.Fatal("original changed")
	}
	if _, err = s.Register(ctx, other, out); err == nil {
		t.Fatal("foreign workspace")
	}
	foreign.Inputs = []uuid.UUID{a.ID}
	if _, err = s.Register(ctx, other, foreign); err == nil {
		t.Fatal("foreign input")
	}
	if err = s.Copy(ctx, foreign.RunKey, a.ID, other, "copy"); err == nil {
		t.Fatal("foreign copy")
	}
	if items, err := s.List(ctx, foreign.InstanceID); err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}

	instance := out.InstanceID
	token := "Bearer test"
	get := func(path string, status int) string {
		t.Helper()
		rr := httptest.NewRecorder()
		router := chi.NewRouter()
		Register(router, NewAccess("example.com", "test", instance), nil, project.Service{Store: db})
		req := httptest.NewRequest("GET", "/api/v1/artifacts"+path, nil)
		req.Header.Set("Authorization", token)
		router.ServeHTTP(rr, req)
		if rr.Code != status {
			t.Fatal(rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	path := "/" + b.ID.String()
	var got Artifact
	check(t, json.Unmarshal([]byte(get(path, 200)), &got))
	if !reflect.DeepEqual(got, metadata(b)) || get(path+"/content", 200) != "BB" {
		t.Fatal(got)
	}
	token = ""
	get(path+"/content", 401)
	token = "Bearer test"
	instance = foreign.InstanceID
	get(path, 404)
	get(path+"/content?instance="+out.InstanceID.String(), 404)
	if get("", 200) != "[]" {
		t.Fatal("leaked list")
	}
	instance = uuid.Nil
	get(path+"/content", 403)
}

func TestInterruptedArtifact(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	check(t, err)
	w, out := setupArtifact(t, db, dir)
	s := artifact.New(db)
	a, err := s.Register(ctx, w, out)
	check(t, err)
	out.NodeRunID = "missing"
	if _, err = s.Register(ctx, w, out); err == nil {
		t.Fatal("unknown node")
	}
	check(t, db.Close())
	db, err = store.Open(ctx, dir)
	check(t, err)
	defer func() { _ = db.Close() }()
	s = artifact.New(db)
	ids, err := s.Unreferenced(ctx, out.InstanceID)
	check(t, err)
	if len(ids) != 1 || ids[0] == a.ID {
		t.Fatal(ids)
	}
	if _, err = s.Open(ctx, out.InstanceID, ids[0]); err == nil {
		t.Fatal("published orphan")
	}
}

func TestArtifactEscape(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, dir)
	check(t, err)
	defer func() { _ = db.Close() }()
	w, out := setupArtifact(t, db, dir)
	s := artifact.New(db)
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret")
	check(t, os.WriteFile(secret, []byte("x"), 0600))
	check(t, os.Symlink(outside, filepath.Join(w.Path(), "escape")))
	check(t, os.Mkdir(filepath.Join(w.Path(), "private"), 0700))
	check(t, os.WriteFile(filepath.Join(w.Path(), "private", "hidden"), []byte("x"), 0600))
	check(t, os.Symlink("private", filepath.Join(w.Path(), "alias")))
	check(t, os.Link(secret, filepath.Join(w.Path(), "hard")))
	a, err := s.Register(ctx, w, out)
	check(t, err)
	for _, path := range []string{secret, "../video", "escape/secret", "alias/hidden", "hard", ".", "video/../video"} {
		out.Path = path
		if _, err := s.Register(ctx, w, out); err == nil {
			t.Fatal(path)
		}
	}
	if s.Copy(ctx, out.RunKey, a.ID, w, "escape/new") == nil {
		t.Fatal("escaped copy")
	}
	file := filepath.Join(dir, "artifacts", out.InstanceID.String(), a.ID.String(), "content")
	check(t, os.Remove(file))
	check(t, os.Symlink(secret, file))
	if _, err := s.Open(ctx, out.InstanceID, a.ID); err == nil {
		t.Fatal("followed storage link")
	}
}
