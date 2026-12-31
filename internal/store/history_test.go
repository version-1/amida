package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/migrations"
)

var definition = json.RawMessage(`{"graph":"fixed"}`)

func newRun(t *testing.T, s *Store) RunKey {
	t.Helper()
	inst, err := s.Register(t.Context(), projectID(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := RunKey{inst.ID, projectID(t)}
	if err := s.CreateRun(t.Context(), key, definition, RunState{Status: "ready"}, Event{Kind: "created"}); err != nil {
		t.Fatal(err)
	}
	return key
}

func readRun(t *testing.T, s *Store, key RunKey) Snapshot {
	t.Helper()
	got, err := s.ReadRun(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestHistoryRecovery(t *testing.T) {
	dir := t.TempDir()
	var key RunKey
	deadline := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	remaining := 3 * time.Minute
	state := RunState{
		Status: "running", Remaining: &remaining, Data: json.RawMessage(`{"input":42}`),
		Nodes:    map[string]NodeState{"n1": {NodeID: "build", Status: "running"}},
		Branches: map[string]BranchState{"b": {EdgeID: "e", JoinID: "join", Status: "active", Workspace: "work"}},
		Waits:    map[string]WaitState{"w": {Kind: "approval", Deadline: &deadline}},
	}
	a := Attempt{NodeRunID: "n1", ID: "first", Status: AttemptRunning}
	t.Run("persist", func(t *testing.T) {
		s := openStore(t, dir)
		key = newRun(t, s)
		if err := s.UpdateRun(t.Context(), key, RunUpdate{1, state, &a, Event{Kind: "started", Payload: json.RawMessage(`{"id":1}`)}}); err != nil {
			t.Fatal(err)
		}
	})
	s := openStore(t, dir)
	ctx := t.Context()
	ids, err := s.RunIDs(ctx, key.InstanceID)
	if err != nil || !reflect.DeepEqual(ids, []uuid.UUID{key.RunID}) {
		t.Fatalf("ids: %v %v", ids, err)
	}
	got := readRun(t, s, key)
	if got.Position != 2 || string(got.Definition) != string(definition) || !reflect.DeepEqual(got.State, state) || !reflect.DeepEqual(got.Attempts["n1"], []Attempt{a}) {
		t.Fatalf("recovered: %+v", got)
	}
	update := func(pos int64, id, status, node string, want error) {
		t.Helper()
		state.Nodes["n1"] = NodeState{NodeID: "build", Status: node}
		var attempt *Attempt
		if id != "" {
			attempt = &Attempt{NodeRunID: "n1", ID: id, Status: status}
		}
		err := s.UpdateRun(ctx, key, RunUpdate{pos, state, attempt, Event{Kind: status}})
		if !errors.Is(err, want) {
			t.Fatalf("position %d: %v, want %v", pos, err, want)
		}
	}
	update(2, "", "done", "done", ErrStaleAttempt)
	update(2, "first", "failed", "retry", nil)
	update(3, "first", "running", "running", ErrStaleAttempt)
	update(3, "second", "running", "running", nil)
	update(4, "first", "done", "done", ErrStaleAttempt)
	update(4, "second", "done", "done", nil)
	update(5, "second", "done", "done", ErrStaleAttempt)
	got = readRun(t, s, key)
	attempts := got.Attempts["n1"]
	if got.Position != 5 || len(attempts) != 2 || attempts[0].Status != "failed" || attempts[1].Status != "done" {
		t.Fatalf("after retry: %+v", got)
	}
	page, err := s.EventsAfter(ctx, key, 1, 2)
	if err != nil || len(page) != 2 || page[0].Position != 2 || page[0].Kind != "started" || string(page[0].Payload) != `{"id":1}` || page[1].Position != 3 || page[1].Kind != "failed" {
		t.Fatalf("first page: %+v %v", page, err)
	}
	page, err = s.EventsAfter(ctx, key, 3, 10)
	if err != nil || len(page) != 2 || page[0].Position != 4 || page[1].Position != 5 || page[1].Kind != "done" {
		t.Fatalf("last page: %+v %v", page, err)
	}
	if page, err = s.EventsAfter(ctx, key, 5, 10); err != nil || len(page) != 0 {
		t.Fatalf("tail: %+v %v", page, err)
	}
}

func TestEventFailureRollsBack(t *testing.T) {
	s := openStore(t, t.TempDir())
	key := newRun(t, s)
	ctx := t.Context()
	before := readRun(t, s, key)
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER fail_event BEFORE INSERT ON run_events
 BEGIN SELECT RAISE(ABORT, 'event failure'); END`); err != nil {
		t.Fatal(err)
	}
	state := RunState{Status: "running", Nodes: map[string]NodeState{"n": {Status: "running"}}}
	update := RunUpdate{1, state, &Attempt{NodeRunID: "n", ID: "a", Status: "running"}, Event{Kind: "start"}}
	if err := s.UpdateRun(ctx, key, update); err == nil {
		t.Fatal("accepted failed event")
	}
	if got := readRun(t, s, key); !reflect.DeepEqual(got, before) {
		t.Fatalf("partial update: %+v", got)
	}
	key.RunID = projectID(t)
	if err := s.CreateRun(ctx, key, definition, state, Event{Kind: "create"}); err == nil {
		t.Fatal("accepted failed creation")
	}
	checkValue(t, s, "SELECT count(*) FROM runs", "1")
	checkValue(t, s, "SELECT count(*) FROM run_events", "1")
}

func TestHistoryIsolation(t *testing.T) {
	s := openStore(t, t.TempDir())
	key := newRun(t, s)
	ctx := t.Context()
	other, err := s.Register(ctx, projectID(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wrong := RunKey{other.ID, key.RunID}
	if _, err := s.ReadRun(ctx, wrong); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("read: %v", err)
	}
	if _, err := s.EventsAfter(ctx, wrong, 0, 10); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("events: %v", err)
	}
	if err := s.UpdateRun(ctx, wrong, RunUpdate{1, RunState{Status: "done"}, nil, Event{Kind: "done"}}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("update: %v", err)
	}
	if ids, err := s.RunIDs(ctx, other.ID); err != nil || len(ids) != 0 {
		t.Fatalf("ids: %v %v", ids, err)
	}
	if err := s.CreateRun(ctx, wrong, definition, RunState{Status: "other"}, Event{Kind: "other"}); err != nil {
		t.Fatal(err)
	}
	if got := readRun(t, s, key); got.Position != 1 || got.State.Status != "ready" {
		t.Fatalf("cross-instance change: %+v", got)
	}
	events, err := s.EventsAfter(ctx, key, 0, 10)
	if err != nil || len(events) != 1 || events[0].Kind != "created" {
		t.Fatalf("events: %v %v", events, err)
	}
}

func TestConcurrentHistory(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir)
	other := openStore(t, dir)
	key := newRun(t, s)
	ctx := t.Context()
	const count = 20
	results := make(chan error, 2)
	for _, writer := range []*Store{s, other} {
		go func() {
			for i := 0; i < count; {
				snap, err := writer.ReadRun(ctx, key)
				if err != nil {
					results <- err
					return
				}
				if snap.Position > 1 && snap.State.Status != fmt.Sprint(snap.Position) {
					results <- fmt.Errorf("inconsistent snapshot: %+v", snap)
					return
				}
				value := fmt.Sprint(snap.Position + 1)
				err = writer.UpdateRun(ctx, key, RunUpdate{snap.Position, RunState{Status: value}, nil, Event{Kind: value}})
				if errors.Is(err, ErrRunConflict) {
					continue
				}
				if err != nil {
					results <- err
					return
				}
				i++
			}
			results <- nil
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	const end = 2*count + 1
	got := readRun(t, s, key)
	events, err := s.EventsAfter(ctx, key, 0, end+1)
	if err != nil || len(events) != end || got.Position != end || got.State.Status != fmt.Sprint(end) {
		t.Fatalf("snapshot=%+v events=%d err=%v", got, len(events), err)
	}
	for i, e := range events {
		if e.Position != int64(i+1) || (i > 0 && e.Kind != fmt.Sprint(i+1)) {
			t.Fatalf("event %d: %+v", i, e)
		}
	}
	if err := s.UpdateRun(ctx, key, RunUpdate{1, RunState{Status: "old"}, nil, Event{Kind: "old"}}); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("stale write: %v", err)
	}
}

func TestConcurrentCompletion(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir)
	other := openStore(t, dir)
	key := newRun(t, s)
	ctx := t.Context()
	state := RunState{Status: "running", Nodes: map[string]NodeState{"n": {Status: "running"}}}
	attempt := Attempt{NodeRunID: "n", ID: "a", Status: AttemptRunning}
	if err := s.UpdateRun(ctx, key, RunUpdate{1, state, &attempt, Event{Kind: "start"}}); err != nil {
		t.Fatal(err)
	}
	state.Nodes["n"] = NodeState{Status: "done"}
	attempt.Status = "done"
	attempt.Result = json.RawMessage(`{"output":42}`)
	update := RunUpdate{2, state, &attempt, Event{Kind: "done"}}
	results := make(chan error, 2)
	for _, writer := range []*Store{s, other} {
		go func() { results <- writer.UpdateRun(ctx, key, update) }()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrRunConflict) {
		t.Fatalf("completion results: %v, %v", first, second)
	}
	got := readRun(t, s, key)
	if got.Position != 3 || !reflect.DeepEqual(got.Attempts["n"], []Attempt{attempt}) {
		t.Fatalf("completion: %+v", got)
	}
	checkValue(t, s, "SELECT count(*) FROM run_events WHERE kind='done'", "1")
}

func TestHistoryMigration(t *testing.T) {
	const name = "00001_registration.sql"
	data, err := migrations.Files.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ctx := t.Context()
	old, err := open(ctx, dir, fstest.MapFS{name: {Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	inst, err := old.Register(ctx, projectID(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	s := openStore(t, dir)
	got, err := s.InstanceByPath(ctx, inst.Path)
	if err != nil || got != inst {
		t.Fatalf("registration: %+v %v", got, err)
	}
	if err := s.CreateRun(ctx, RunKey{inst.ID, projectID(t)}, definition, RunState{Status: "ready"}, Event{Kind: "created"}); err != nil {
		t.Fatal(err)
	}
}
