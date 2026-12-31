package api

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/artifact"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/engine"
	"github.com/version-1/amida/internal/project"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

type runPlan struct {
	Graph engine.Graph
}

// prepareRun validates the entire snapshot before allocating a workspace.
func prepareRun(fixed *workflow.Snapshot, input any) (*runPlan, error) {
	g, err := engine.CompileSnapshotWithActions(*fixed, func(n *engine.Node) error {
		if err := json.Unmarshal(n.Action, &n.Local); err != nil {
			return err
		}
		return n.Local.Validate()
	})
	if err != nil {
		return nil, err
	}
	if err := g.Input.Validate(input); err != nil {
		return nil, err
	}
	return &runPlan{Graph: g}, nil
}

func values(s engine.State) *workflow.Values {
	v, _ := workflow.NewValues(s.GraphRunID, s.Input, nil, s.Successes)
	return v
}

func (p *runPlan) Publish(s engine.State) (map[string]any, error) {
	return values(s).Publish(p.Graph.Publish, p.Graph.Output)
}

func (p *runPlan) Scheduler(service project.Service, app *codex.Supervisor, key store.RunKey, root workspace.Workspace, restored ...workspace.Workspace) engine.Scheduler {
	var retries sync.Map
	var mu sync.RWMutex
	spaces := map[string]workspace.Workspace{root.Path(): root}
	for _, w := range restored {
		spaces[w.Path()] = w
	}
	fork := func(_ context.Context, parent, id string, count int) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		children, err := spaces[parent].Fork(id, count)
		paths := make([]string, len(children))
		for i, w := range children {
			paths[i] = w.Path()
			spaces[w.Path()] = w
		}
		return paths, err
	}
	isolate := func(_ context.Context, parent string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		child, err := spaces[parent].Child(true)
		if err != nil {
			return "", err
		}
		spaces[child.Path()] = child
		return child.Path(), nil
	}
	execute := func(ctx context.Context, d engine.Dispatch) engine.Response {
		if d.Node.Agent != nil {
			mu.RLock()
			work := spaces[d.Workspace]
			mu.RUnlock()
			return executeAgent(ctx, app, service, key, work, d.Node.Agent, d, &retries)
		}
		if _, err := service.ForExecution(ctx, key.InstanceID); err != nil {
			return engine.Response{Result: engine.Result{Error: engine.Permission}}
		}
		n := d.Node
		a := action.Attempt{
			ID: d.ID, Workspace: d.Workspace, Values: values(d.State),
			Action: n.Local, Input: n.Input, InputSchema: n.InputSchema, OutputSchema: n.Output,
		}
		res := action.Executor{Lookup: service.Lookup(ctx, key.InstanceID)}.Run(ctx, a)
		result := engine.Result{Output: res.Output, Error: engine.ErrorClass(res.Failure)}
		if res.Canceled {
			result.Error = engine.Execution
		}
		if result.Error == "" && len(n.Artifacts) > 0 {
			mu.RLock()
			w := spaces[d.Workspace]
			mu.RUnlock()
			refs, err := a.RegisterExports(ctx, artifact.New(service.Store), key, d.Work.Run.ID, w, n.Artifacts, res.Output)
			if err != nil {
				result.Error = engine.Execution
			} else {
				result.Artifacts = refs
			}
		}
		result.At = time.Now()
		return engine.Response{Result: result}
	}
	reconcile := func(ctx context.Context, d engine.Dispatch) (*engine.Response, engine.Monitor) {
		mu.RLock()
		work := spaces[d.Workspace]
		mu.RUnlock()
		return reconcileAttempt(ctx, app, service, key, work, d)
	}
	return engine.Scheduler{Reconcile: reconcile, Key: key, Graph: p.Graph, Slots: p.Graph.MaxParallel, Root: root.Path(), Fork: fork, Isolate: isolate, Execute: execute}
}
