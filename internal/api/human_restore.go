package api

import (
	"context"
	"encoding/json"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

func pendingDecision(snap store.Snapshot) bool {
	for _, wait := range snap.State.Waits {
		if wait.Kind == store.HumanApproval || wait.Kind == engine.WaitingRecovery {
			return true
		}
	}
	return false
}

func (r *runs) restoreDecisions(service project.Service, instance uuid.UUID, app *codex.Supervisor) {
	ctx := context.Background()
	db := service.Store
	ids, err := db.RunIDs(ctx, instance)
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		key := store.RunKey{InstanceID: instance, RunID: id}
		snap, err := db.ReadRun(ctx, key)
		if err != nil || !pendingDecision(snap) {
			continue
		}
		var graph engine.GraphRun
		if json.Unmarshal(snap.State.Data, &graph) != nil {
			continue
		}
		plan, err := prepareRun(&workflow.Snapshot{Workflow: snap.Definition}, graph.State.Input)
		if err != nil {
			continue
		}
		dir := filepath.Join(db.DataDir(), "workspaces", instance.String(), id.String())
		root, err := workspace.Reopen(dir, filepath.Join(dir, "root"))
		if err != nil {
			continue
		}
		var branches []workspace.Workspace
		for _, b := range snap.State.Branches {
			if w, e := workspace.Reopen(dir, b.Workspace); e == nil {
				branches = append(branches, w)
			}
		}
		plan.app = app
		// Resolved input can include secrets. It is never persisted across
		// daemon restarts, so only Fail and Cancel remain available.
		changed := false
		for node, wait := range snap.State.Waits {
			if wait.Kind != engine.WaitingRecovery {
				continue
			}
			var recovery engine.Recovery
			if json.Unmarshal(wait.Data, &recovery) != nil || !recovery.Stopped || recovery.Decision != "" {
				continue
			}
			recovery.InputUnavailable = true
			wait.Data, _ = json.Marshal(recovery)
			snap.State.Waits[node] = wait
			changed = true
		}
		if changed {
			if err := db.UpdateRun(ctx, key, store.RunUpdate{ExpectedPosition: snap.Position, State: snap.State, Event: store.Event{Kind: "recovery_input_unavailable"}}); err != nil {
				continue
			}
		}
		s := plan.Scheduler(service, key, root, branches...)
		r.start(runStore{db, plan}, s)
	}
}
