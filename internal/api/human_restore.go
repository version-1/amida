package api

import (
	"context"
	"encoding/json"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

func pendingHuman(snap store.Snapshot) bool {
	for _, wait := range snap.State.Waits {
		if wait.Kind == store.HumanApproval {
			return true
		}
	}
	return false
}

func (r *runs) restoreHuman(service project.Service, instance uuid.UUID) {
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
		if err != nil || !pendingHuman(snap) {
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
		s := plan.Scheduler(service, key, root, branches...)
		r.start(runStore{db, plan}, s)
	}
}
