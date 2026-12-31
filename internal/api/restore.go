package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

func (r *runs) restoreRuns(service project.Service, instance uuid.UUID, app *codex.Supervisor) {
	ctx := context.Background()
	ids, err := service.Store.UnfinishedRunIDs(ctx, instance)
	if err != nil {
		slog.Error("cannot list unfinished runs", "instance", instance)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		key := store.RunKey{InstanceID: instance, RunID: id}
		if err := r.restoreRun(ctx, service, key, app); err != nil {
			slog.Warn("cannot restore run", "run", id)
		}
	}
}

func (r *runs) restoreRun(ctx context.Context, service project.Service, key store.RunKey, app *codex.Supervisor) error {
	db := service.Store
	snap, err := db.ReadRun(ctx, key)
	if err != nil {
		return err
	}
	switch snap.State.Status {
	case string(engine.Ready), string(engine.Running), string(engine.Waiting):
	default:
		return nil
	}
	var graph engine.GraphRun
	if err := json.Unmarshal(snap.State.Data, &graph); err != nil {
		return err
	}
	if graph.Outcome() != "" {
		return nil
	}
	var fixed workflow.Snapshot
	if err := json.Unmarshal(snap.Definition, &fixed); err != nil {
		return err
	}
	fixed.Workflow = snap.Definition
	plan, err := prepareRun(&fixed, graph.State.Input)
	if err != nil {
		return err
	}
	dir := filepath.Join(db.DataDir(), "workspaces", key.InstanceID.String(), key.RunID.String())
	root, err := workspace.Reopen(dir, filepath.Join(dir, "root"))
	if err != nil {
		return err
	}
	spaces, err := reopenWorkspaces(dir, graph, snap.State)
	if err != nil {
		return err
	}
	if err := db.DisconnectRunApprovals(ctx, key); err != nil {
		return err
	}
	if err := engine.InvalidateRetryInput(ctx, db, key, snap, graph); err != nil {
		return err
	}
	s := plan.Scheduler(service, app, key, root, spaces...)
	r.start(runStore{db, plan}, s)
	return nil
}

// Child roots can be isolated even when the parent has no parallel branches.
func reopenWorkspaces(dir string, graph engine.GraphRun, state store.RunState) ([]workspace.Workspace, error) {
	paths := map[string]bool{}
	for _, b := range state.Branches {
		paths[b.Workspace] = true
	}
	pending := graph.Pending
	for len(pending) > 0 {
		w := pending[0]
		pending = pending[1:]
		if w.Child != nil {
			if w.Child.Run == nil {
				return nil, errors.New("missing child run")
			}
			paths[w.Child.Root] = true
			pending = append(pending, w.Child.Run.Pending...)
		}
	}
	var spaces []workspace.Workspace
	for path := range paths {
		w, err := workspace.Reopen(dir, path)
		if err != nil {
			return nil, err
		}
		spaces = append(spaces, w)
	}
	return spaces, nil
}

// The reservation predates dispatch. Without positive evidence of completion
// even a local command or HTTP request may already have produced side effects.
func reconcileAttempt(ctx context.Context, app *codex.Supervisor, service project.Service, key store.RunKey, work workspace.Workspace, d engine.Dispatch) (*engine.Response, engine.Monitor) {
	recovery := engine.Recovery{AttemptID: d.ID, InputUnavailable: true, Diff: "diff unavailable"}
	db := service.Store
	hold := func(obs codex.TurnObservation) *engine.Response {
		recovery.Stopped = obs.Stopped && recovery.TurnID != ""
		recovery.History = obs.History
		if recovery.ThreadID != "" {
			_ = db.HoldTurn(context.WithoutCancel(ctx), d.ID)
		}
		wait, _ := recovery.Wait()
		return &engine.Response{Wait: wait}
	}
	if d.Node.Agent == nil {
		return hold(codex.TurnObservation{}), nil
	}
	saved, err := db.CodexAttempt(ctx, d.ID)
	if err != nil || saved.Active != 1 || saved.Cwd != work.Path() {
		return hold(codex.TurnObservation{}), nil
	}
	recovery.ThreadID, recovery.TurnID = saved.ThreadID, saved.TurnID
	profile, err := service.ForExecution(ctx, key.InstanceID)
	if err != nil || app == nil {
		return hold(codex.TurnObservation{}), nil
	}
	// Original secret values cannot be recovered to filter a returned message.
	if _, err := values(d.State).NodeInput(d.Node.Input, d.Node.InputSchema, nil); err != nil {
		return hold(codex.TurnObservation{}), nil
	}
	origin := store.Approval{InstanceID: key.InstanceID, ProjectID: profile.ProjectID, RunID: key.RunID.String(), NodeID: d.Work.Run.ID, AttemptID: d.ID}
	// Generations are process-local. Zero identifies a previous daemon.
	old := &codex.ActiveTurn{Scope: codex.Scope{ThreadID: saved.ThreadID, TurnID: saved.TurnID}}
	active, obs, err := app.Reattach(ctx, db, old, origin)
	if err != nil {
		return hold(obs), nil
	}
	turn := action.RestoreAgentTurn(d.Node.Agent, db, key, work, origin.NodeID, d.ID, active)
	finish := func(response engine.Response) *engine.Response {
		status := "succeeded"
		if response.Result.Error != "" {
			status = "failed"
		}
		response.AfterCommit = func(ctx context.Context) error {
			err := db.EndHistory(ctx, d.ID, status, string(response.Result.Error))
			if errors.Is(err, store.ErrStaleAttempt) {
				err = nil
			}
			return errors.Join(err, turn.Complete(ctx))
		}
		return &response
	}
	if obs.Running {
		return nil, func() engine.Response {
			response, last, err := monitorAgent(ctx, app, db, turn, origin)
			if err != nil {
				return *hold(last)
			}
			return *finish(response)
		}
	}
	if obs.Completion != nil {
		if response, ok := acceptAgent(ctx, turn, *obs.Completion); ok {
			return finish(response), nil
		}
	}
	return hold(obs), nil
}
