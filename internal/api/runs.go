package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

// The API uses positive JS-safe integers. Project versions are SHA-256 hex.
func workflowInfo(p store.Profile, path string, f project.File) Workflow {
	version, _ := strconv.ParseUint(f.Version[:13], 16, 52)
	return Workflow{ProjectId: p.ProjectID.String(), Path: &path, WorkflowId: base64.RawURLEncoding.EncodeToString([]byte(path)), Version: int(version) + 1}
}

func (s server) ListWorkflows(w http.ResponseWriter, r *http.Request) {
	if s.service.Store == nil {
		unavailable(w)
		return
	}
	ctx, id := r.Context(), Instance(r)
	p, err := s.service.Store.Profile(ctx, id)
	if err != nil {
		fileError(w, err)
		return
	}
	files, err := s.service.ListFiles(ctx, id)
	if err != nil {
		fileError(w, err)
		return
	}
	list := []Workflow{}
	for _, entry := range files {
		if entry.Kind != "workflow" {
			continue
		}
		f, err := s.service.ReadFile(ctx, id, entry.Path)
		if err != nil {
			fileError(w, err)
			return
		}
		list = append(list, workflowInfo(p, entry.Path, f))
	}
	writeJSON(w, 200, list)
}

func (s server) StartRun(w http.ResponseWriter, r *http.Request, id WorkflowId) {
	if s.service.Store == nil {
		unavailable(w)
		return
	}
	ctx, instance := r.Context(), Instance(r)
	p, err := s.service.ForExecution(ctx, instance)
	if errors.Is(err, project.ErrUntrusted) {
		deny(w, 403)
		return
	}
	if err != nil {
		fileError(w, err)
		return
	}
	var body struct {
		Version int
		Input   map[string]any
	}
	body.Input = map[string]any{}
	if !decode(w, r, &body) {
		return
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(id)
	path := string(raw)
	if err != nil || workflow.FileKind(path) != "workflow" || body.Version < 1 || body.Input == nil {
		invalid(w)
		return
	}
	f, err := s.service.ReadFile(ctx, instance, path)
	if err != nil {
		fileError(w, err)
		return
	}
	info := workflowInfo(p, path, f)
	if info.Version != body.Version {
		fileError(w, project.ErrConflict)
		return
	}
	fixed, err := workflow.Freeze(path, func(name string) (string, error) {
		if name == path {
			return f.Content, nil
		}
		file, err := s.service.ReadFile(ctx, instance, name)
		return file.Content, err
	})
	if err != nil {
		invalid(w)
		return
	}
	plan, err := prepareRun(fixed, body.Input)
	if err != nil {
		invalid(w)
		return
	}
	plan.app = s.app
	key := store.RunKey{InstanceID: instance, RunID: uuid.New()}
	initial, err := engine.InitialState(engine.StartGraph(key.RunID.String(), plan.Start, body.Input))
	if err != nil {
		invalid(w)
		return
	}
	var def map[string]any
	if json.Unmarshal(fixed.Workflow, &def) != nil {
		invalid(w)
		return
	}
	def["workflowId"], def["version"], def["projectId"], def["path"], def["shared"] = info.WorkflowId, info.Version, info.ProjectId, path, fixed.Shared
	data, err := json.Marshal(def)
	if err != nil {
		invalid(w)
		return
	}
	db := s.service.Store
	root, err := workspace.Create(filepath.Join(db.DataDir(), "workspaces"), instance.String(), key.RunID.String())
	if err != nil {
		runError(w)
		return
	}
	if err = s.launch(ctx, runStore{db, plan}, plan.Scheduler(s.service, key, root), data, initial); err != nil {
		_ = os.RemoveAll(filepath.Dir(root.Path()))
		runError(w)
		return
	}
	writeJSON(w, 201, Run{Workflow: info, RunId: key.RunID.String(), Status: initial.Status, EventPosition: 1})
}

func runError(w http.ResponseWriter) {
	writeJSON(w, 500, ApiError{Code: "run_error", Message: "Run operation failed"})
}

func (s server) key(w http.ResponseWriter, r *http.Request, id string) (store.RunKey, bool) {
	if s.run != nil && !RequireResource(s.run, id, w, r) {
		return store.RunKey{}, false
	}
	if s.service.Store == nil {
		unavailable(w)
		return store.RunKey{}, false
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		deny(w, 404)
		return store.RunKey{}, false
	}
	return store.RunKey{InstanceID: Instance(r), RunID: parsed}, true
}

func (s server) read(ctx context.Context, key store.RunKey) (Run, error) {
	snap, err := s.service.Store.ReadRun(ctx, key)
	if err != nil {
		return Run{}, err
	}
	result := Run{RunId: key.RunID.String(), Status: snap.State.Status, EventPosition: int(snap.Position)}
	if err = json.Unmarshal(snap.Definition, &result.Workflow); err != nil {
		return Run{}, err
	}
	nodes := map[string]string{}
	for id, n := range snap.State.Nodes {
		nodes[id] = n.Status
	}
	result.Nodes = &nodes
	if result.Status == "succeeded" {
		var data struct{ Output *map[string]any }
		if err = json.Unmarshal(snap.State.Data, &data); err != nil {
			return Run{}, err
		}
		result.Output = data.Output
	}
	return result, nil
}

func (s server) ListRuns(w http.ResponseWriter, r *http.Request) {
	if s.service.Store == nil {
		unavailable(w)
		return
	}
	ctx, id := r.Context(), Instance(r)
	ids, err := s.service.Store.RunIDs(ctx, id)
	if err != nil {
		runError(w)
		return
	}
	list := make([]Run, 0, len(ids))
	for _, run := range ids {
		item, err := s.read(ctx, store.RunKey{InstanceID: id, RunID: run})
		if err != nil {
			runError(w)
			return
		}
		list = append(list, item)
	}
	writeJSON(w, 200, list)
}

func (s server) GetRun(w http.ResponseWriter, r *http.Request, id RunId) {
	key, ok := s.key(w, r, id)
	if !ok {
		return
	}
	item, err := s.read(r.Context(), key)
	if err != nil {
		fileError(w, err)
		return
	}
	writeJSON(w, 200, item)
}

func (s server) CancelRun(w http.ResponseWriter, r *http.Request, id RunId) {
	key, ok := s.key(w, r, id)
	if !ok {
		return
	}
	if err := s.cancel(r.Context(), key); err != nil {
		runError(w)
		return
	}
	item, err := s.read(r.Context(), key)
	if err != nil {
		fileError(w, err)
		return
	}
	switch item.Status {
	case "succeeded", "failed", "cancelled":
		writeJSON(w, 202, item)
	default:
		writeJSON(w, 409, ApiError{Code: "run_not_owned", Message: "No active scheduler for this run"})
	}
}

func (s server) GetRunHistory(w http.ResponseWriter, r *http.Request, id RunId) {
	key, ok := s.key(w, r, id)
	if !ok {
		return
	}
	ctx := r.Context()
	snap, err := s.service.Store.ReadRun(ctx, key)
	if err != nil {
		fileError(w, err)
		return
	}
	events, err := s.service.Store.EventsAfter(ctx, key, 0, snap.Position)
	if err != nil {
		runError(w)
		return
	}
	statuses := map[string]string{}
	for _, h := range snap.Attempts {
		for _, a := range h {
			statuses[a.ID] = a.Status
		}
	}
	changes := make([]RunChange, 0, len(events))
	for _, event := range events {
		c := RunChange{Kind: event.Kind, Position: int(event.Position)}
		var payload struct{ RunID, AttemptID string }
		if json.Unmarshal(event.Payload, &payload) == nil && payload.AttemptID != "" {
			c.NodeRunId, c.AttemptId = &payload.RunID, &payload.AttemptID
			status := statuses[payload.AttemptID]
			if event.Kind == "attempt_started" {
				status = store.AttemptRunning
			}
			c.Status = &status
		}
		changes = append(changes, c)
	}
	writeJSON(w, 200, changes)
}
