package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workspace"
)

func hasAgent(graph engine.Graph) bool {
	for _, n := range graph.Nodes {
		if n.Agent != nil || n.Child != nil && hasAgent(*n.Child) {
			return true
		}
	}
	return false
}

func executeAgent(ctx context.Context, app *codex.Supervisor, service project.Service, key store.RunKey, work workspace.Workspace, plan *action.AgentPlan, d engine.Dispatch, retries *sync.Map) engine.Response {
	failure := engine.Response{Result: engine.Result{Error: engine.Execution}}
	if app == nil {
		return failure
	}
	profile, err := service.ForExecution(ctx, key.InstanceID)
	if err != nil {
		return engine.Response{Result: engine.Result{Error: engine.Permission}}
	}
	db := service.Store
	node := d.Work.Run.ID
	origin := store.Approval{InstanceID: key.InstanceID, ProjectID: profile.ProjectID, RunID: key.RunID.String(), NodeID: node, AttemptID: d.ID}
	before := inventory(d.Workspace)
	durable := context.WithoutCancel(ctx)
	checkpoint := func() error { return db.HoldTurn(durable, d.ID) }
	var turn *action.AgentTurn
	if d.Resume != nil {
		var r engine.Recovery
		if d.Resume.Kind != engine.WaitingRecovery || json.Unmarshal(d.Resume.Data, &r) != nil || !r.Stopped || r.Decision != "retry" {
			return failure
		}
		previous, ok := retries.LoadAndDelete(r.AttemptID)
		if !ok {
			return failure
		}
		old := previous.(*action.AgentTurn)
		if old.ThreadID != r.ThreadID || old.TurnID != r.TurnID || db.FinishTurn(ctx, r.AttemptID) != nil {
			return failure
		}
		turn, err = old.Retry(ctx, app, db, d.ID, checkpoint)
	} else {
		a := action.AgentAttempt{InstanceID: key.InstanceID, GraphRunID: d.State.GraphRunID, NodeRunID: node, Turn: codex.TurnRequest{AttemptID: d.ID}}
		for _, b := range d.Work.Path {
			if b.Count > 1 {
				a.BranchPath = append(a.BranchPath, fmt.Sprintf("%s/%d", b.ForkID, b.Index))
			}
		}
		run := action.AgentRun{RunID: key.RunID, Workspace: work, Values: values(d.State), Attempt: a}
		turn, err = (action.Executor{Lookup: service.Lookup(ctx, key.InstanceID)}).StartAgent(ctx, plan, run, app, db, checkpoint)
	}
	var observed codex.TurnObservation
	if err == nil {
		var response engine.Response
		response, observed, err = monitorAgent(ctx, app, db, turn, origin)
		if err == nil {
			return response
		}
	}
	saved, readErr := db.CodexAttempt(durable, d.ID)
	if readErr != nil || saved.Active != 1 {
		return failure
	}
	if err := db.HoldTurn(durable, d.ID); err != nil {
		// Never turn a storage error into an automatic resend.
		observed.Stopped = false
	}
	r := engine.Recovery{AttemptID: d.ID, ThreadID: saved.ThreadID, TurnID: saved.TurnID, Stopped: observed.Stopped && turn != nil,
		Diff: app.MaskEvidence(workspaceDiff(before, inventory(d.Workspace))), History: observed.History}
	if r.Stopped {
		retries.Store(d.ID, turn)
	}
	wait, err := r.Wait()
	if err != nil {
		return failure
	}
	return engine.Response{Wait: wait}
}

func monitorAgent(ctx context.Context, app *codex.Supervisor, db *store.Store, turn *action.AgentTurn, origin store.Approval) (engine.Response, codex.TurnObservation, error) {
	var observation codex.TurnObservation
	for {
		event, err := turn.NextEvent(ctx)
		if err != nil && context.Cause(ctx) == errShutdown {
			return engine.Response{}, observation, errShutdown
		}
		if err != nil && ctx.Err() != nil {
			stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if err = turn.Interrupt(stop); err == nil {
				for err == nil && event.Method != "turn/completed" {
					event, err = turn.NextEvent(stop)
				}
			}
			if err != nil {
				return engine.Response{}, observation, err
			}
		}
		if err != nil {
			var active *codex.ActiveTurn
			active, observation, err = app.Reattach(ctx, db, turn.ActiveTurn, origin)
			if err != nil {
				return engine.Response{}, observation, err
			}
			turn.Resume(active)
			if observation.Running {
				continue
			}
			event = *observation.Completion
		}
		if response, done := acceptAgent(ctx, turn, event); done {
			return response, observation, nil
		}
	}
}

func acceptAgent(ctx context.Context, turn *action.AgentTurn, event codex.Event) (engine.Response, bool) {
	result, done := turn.Accept(ctx, event)
	if !done {
		return engine.Response{}, false
	}
	out := engine.Result{Error: engine.ErrorClass(result.Failure), Output: result.Output, Artifacts: result.Artifacts, At: time.Now()}
	if result.Canceled {
		out.Error = engine.Execution
	}
	return engine.Response{Result: out, AfterCommit: turn.Complete}, true
}

// Compare paths and file metadata without reading contents or following links.
func inventory(root string) map[string]string {
	files := map[string]string{}
	err := fs.WalkDir(os.DirFS(root), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files[path] = fmt.Sprint(info.Mode(), info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return nil
	}
	return files
}

func workspaceDiff(before, after map[string]string) string {
	if before == nil || after == nil {
		return "diff unavailable"
	}
	var changes []string
	for path, value := range after {
		if old, ok := before[path]; !ok {
			changes = append(changes, "+ "+path)
		} else if old != value {
			changes = append(changes, "M "+path)
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			changes = append(changes, "- "+path)
		}
	}
	slices.Sort(changes)
	return strings.Join(changes, "\n")
}
