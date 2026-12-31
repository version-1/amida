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

type milliseconds time.Duration

func (m *milliseconds) UnmarshalJSON(data []byte) error {
	var n int64
	if json.Unmarshal(data, &n) != nil || n < 1 || n > (1<<63-1)/int64(time.Millisecond) {
		return workflow.ErrInvalid
	}
	*m = milliseconds(time.Duration(n) * time.Millisecond)
	return nil
}

type node struct {
	ID      string
	Timeout milliseconds `json:"timeout_ms"`
	Action  struct {
		action.Definition
		Prompt  string
		Wait    milliseconds `json:"wait_timeout_ms"`
		Timeout milliseconds `json:"timeout_ms"`
	}
	Input       workflow.Bindings
	InputSchema any `json:"input_schema"`
	Output      any
	Artifacts   []action.Export
	Retry       engine.RetryPolicy
	Required    *bool
	OnFailure   engine.FailurePolicy `json:"on_failure"`
	Join        *engine.Join
}

type runPlan struct {
	app      *codex.Supervisor
	agents   map[string]*action.AgentPlan
	Graph    engine.Graph
	Slots    int
	Start    string
	attempts map[string]action.Attempt
	exports  map[string][]action.Export
	publish  workflow.Bindings
	output   *workflow.Schema
}

func compile(doc any) (*workflow.Schema, error) {
	if doc == nil {
		return nil, nil
	}
	return workflow.CompileSchema(doc)
}

// prepareRun validates the complete local execution plan before allocating a workspace.
func prepareRun(fixed *workflow.Snapshot, input any) (*runPlan, error) {
	var def struct {
		Timeout milliseconds `json:"timeout_ms"`
		Include bool         `json:"include_human_wait"`
		Slots   int          `json:"max_parallel"`
		Root    struct {
			Start         string
			Input, Output any
			Publish       workflow.Bindings
			Nodes         []node
			Edges         []struct {
				From string
				engine.Edge
			}
			Timeout milliseconds `json:"timeout_ms"`
			Limit   int          `json:"max_node_runs"`
		}
	}
	if err := json.Unmarshal(fixed.Workflow, &def); err != nil {
		return nil, err
	}
	root := def.Root
	in, err := compile(root.Input)
	if err != nil || in.Validate(input) != nil {
		return nil, workflow.ErrInvalid
	}
	out, err := compile(root.Output)
	if err != nil {
		return nil, err
	}
	p := &runPlan{Slots: max(1, def.Slots), Start: root.Start, output: out, publish: root.Publish,
		Graph:    engine.Graph{IncludeHumanWait: def.Include, Nodes: map[string]engine.Node{}, Joins: map[string]engine.Join{}, MaxNodeRuns: root.Limit, WorkflowTimeout: time.Duration(def.Timeout), Timeout: time.Duration(root.Timeout)},
		attempts: map[string]action.Attempt{}, exports: map[string][]action.Export{}}
	var raw struct {
		Root struct{ Nodes []json.RawMessage }
	}
	if err := json.Unmarshal(fixed.Workflow, &raw); err != nil {
		return nil, err
	}
	p.agents = make(map[string]*action.AgentPlan)
	for i, n := range root.Nodes {
		var human *action.Human
		if n.Action.Type == "human" {
			human = &action.Human{Prompt: n.Action.Prompt}
			if human.Validate() != nil {
				return nil, workflow.ErrInvalid
			}
		} else if n.Action.Type == "agent" {
			agent, err := action.CompileAgent(raw.Root.Nodes[i])
			if err != nil {
				return nil, err
			}
			p.agents[n.ID] = agent
		} else if err := n.Action.Validate(); err != nil {
			return nil, err
		}
		inputSchema, err := compile(n.InputSchema)
		if err != nil {
			return nil, err
		}
		outputSchema, err := compile(n.Output)
		if err != nil {
			return nil, err
		}
		p.attempts[n.ID] = action.Attempt{Action: n.Action.Definition, Input: n.Input, InputSchema: inputSchema, OutputSchema: outputSchema}
		p.exports[n.ID] = n.Artifacts
		p.Graph.Nodes[n.ID] = engine.Node{Human: human, Input: n.Input, InputSchema: inputSchema, WaitTimeout: time.Duration(n.Action.Wait), Timeout: time.Duration(n.Timeout), ActionTimeout: time.Duration(n.Action.Timeout), Output: outputSchema, Retry: n.Retry, Required: n.Required, OnFailure: n.OnFailure}
		if n.Join != nil {
			p.Graph.Joins[n.ID] = *n.Join
		}
	}
	for _, e := range root.Edges {
		n := p.Graph.Nodes[e.From]
		n.Edges = append(n.Edges, e.Edge)
		p.Graph.Nodes[e.From] = n
	}
	return p, nil
}

func values(s engine.State) *workflow.Values {
	v, _ := workflow.NewValues(s.GraphRunID, s.Input, nil, s.Successes)
	return v
}

func (p *runPlan) Publish(s engine.State) (map[string]any, error) {
	return values(s).Publish(p.publish, p.output)
}

func (p *runPlan) Scheduler(service project.Service, key store.RunKey, root workspace.Workspace, restored ...workspace.Workspace) engine.Scheduler {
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
	var retries sync.Map
	execute := func(ctx context.Context, d engine.Dispatch) engine.Response {
		profile, err := service.ForExecution(ctx, key.InstanceID)
		if err != nil {
			return engine.Response{Result: engine.Result{Error: engine.Permission}}
		}
		n := d.Work.Run
		if agent := p.agents[n.NodeID]; agent != nil {
			mu.RLock()
			work := spaces[d.Workspace]
			mu.RUnlock()
			return executeAgent(ctx, p.app, service, key, profile, work, agent, d, &retries)
		}
		a := p.attempts[n.NodeID]
		a.ID, a.Workspace, a.Values = d.ID, d.Workspace, values(d.State)
		res := action.Executor{Lookup: service.Lookup(ctx, key.InstanceID)}.Run(ctx, a)
		result := engine.Result{Output: res.Output, Error: engine.ErrorClass(res.Failure)}
		if res.Canceled {
			result.Error = engine.Execution
		}
		if result.Error == "" && len(p.exports[n.NodeID]) > 0 {
			mu.RLock()
			w := spaces[d.Workspace]
			mu.RUnlock()
			refs, err := a.RegisterExports(ctx, artifact.New(service.Store), key, n.ID, w, p.exports[n.NodeID], res.Output)
			if err != nil {
				result.Error = engine.Execution
			} else {
				result.Artifacts = refs
			}
		}
		result.At = time.Now()
		return engine.Response{Result: result}
	}
	return engine.Scheduler{Key: key, Graph: p.Graph, Slots: p.Slots, Root: root.Path(), Fork: fork, Execute: execute}
}
