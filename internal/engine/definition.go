package engine

import (
	"encoding/json"
	"time"

	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/workflow"
)

// CompileSnapshot rebuilds the execution plan from the stored, validated snapshot.
func CompileSnapshot(snapshot workflow.Snapshot) (Graph, error) {
	return CompileSnapshotWithActions(snapshot, nil)
}

// CompileSnapshotWithActions lets the runner prepare each executable leaf once,
// including leaves in shared graphs. The scheduler handles graph and human nodes.
func CompileSnapshotWithActions(snapshot workflow.Snapshot, prepare func(*Node) error) (Graph, error) {
	var doc struct {
		Root    json.RawMessage
		Slots   int          `json:"max_parallel"`
		Timeout milliseconds `json:"timeout_ms"`
		Include bool         `json:"include_human_wait"`
	}
	if prepare != nil {
		local := prepare
		prepare = func(n *Node) error {
			if n.Agent != nil {
				return nil
			}
			return local(n)
		}
	}
	if err := json.Unmarshal(snapshot.Workflow, &doc); err != nil {
		return Graph{}, err
	}
	c := compiler{prepare: prepare, snapshot: snapshot, shared: make(map[[2]string]*Graph)}
	g, err := c.graph(doc.Root, 0)
	g.MaxParallel = max(1, doc.Slots)
	g.WorkflowTimeout = time.Duration(doc.Timeout)
	g.IncludeHumanWait = doc.Include
	return g, err
}

type nodeDefinition struct {
	ID          string
	Input       workflow.Bindings
	InputSchema any `json:"input_schema"`
	Output      any
	Action      json.RawMessage
	Artifacts   []action.Export
	Timeout     milliseconds `json:"timeout_ms"`
	Retry       RetryPolicy
	Required    *bool
	OnFailure   FailurePolicy `json:"on_failure"`
	Join        *Join
}

type milliseconds time.Duration

func (m *milliseconds) UnmarshalJSON(data []byte) error {
	var n int64
	if json.Unmarshal(data, &n) != nil || n < 1 || n > (1<<63-1)/int64(time.Millisecond) {
		return workflow.ErrInvalid
	}
	*m = milliseconds(time.Duration(n) * time.Millisecond)
	return nil
}

type compiler struct {
	prepare  func(*Node) error
	snapshot workflow.Snapshot
	shared   map[[2]string]*Graph
}

func (c *compiler) graph(data json.RawMessage, depth int) (Graph, error) {
	var d struct {
		Start         string
		Input, Output any
		Publish       workflow.Bindings
		Nodes         []json.RawMessage
		Edges         []struct {
			From string
			Edge
		}
		Timeout milliseconds `json:"timeout_ms"`
		Limit   int          `json:"max_node_runs"`
	}
	if depth > 128 || json.Unmarshal(data, &d) != nil || d.Start == "" {
		return Graph{}, workflow.ErrInvalid
	}
	g := Graph{Start: d.Start, Publish: d.Publish, Nodes: map[string]Node{}, Joins: map[string]Join{}, MaxNodeRuns: d.Limit, Timeout: time.Duration(d.Timeout)}
	var err error
	if g.Input, err = workflow.CompileSchema(d.Input); err != nil {
		return Graph{}, err
	}
	if g.Output, err = workflow.CompileSchema(d.Output); err != nil {
		return Graph{}, err
	}
	for _, raw := range d.Nodes {
		var def nodeDefinition
		if err = json.Unmarshal(raw, &def); err != nil {
			return Graph{}, err
		}
		var a struct {
			action.GraphCall
			Timeout milliseconds `json:"timeout_ms"`
			Wait    milliseconds `json:"wait_timeout_ms"`
		}
		if err = json.Unmarshal(def.Action, &a); err != nil {
			return Graph{}, err
		}
		n := Node{
			Action: def.Action, Artifacts: def.Artifacts, Input: def.Input,
			Timeout: time.Duration(def.Timeout), ActionTimeout: time.Duration(a.Timeout),
			WaitTimeout: time.Duration(a.Wait), Retry: def.Retry, Required: def.Required, OnFailure: def.OnFailure,
		}
		if def.InputSchema != nil {
			if n.InputSchema, err = workflow.CompileSchema(def.InputSchema); err != nil {
				return Graph{}, err
			}
		}
		if a.Type == "agent" {
			n.Agent, err = action.CompileAgent(raw)
			if err != nil {
				return Graph{}, err
			}
		}
		if def.Output != nil {
			if n.Output, err = workflow.CompileSchema(def.Output); err != nil {
				return Graph{}, err
			}
		}
		switch a.Type {
		case "human":
			n.Human = new(action.Human)
			if json.Unmarshal(def.Action, n.Human) != nil || n.Human.Validate() != nil {
				return Graph{}, workflow.ErrInvalid
			}
		case "graph":
			n.Child, err = c.child(a.GraphCall, depth)
			if err != nil {
				return Graph{}, err
			}
			n.Isolated = a.Workspace == "isolated"
		default:
			if c.prepare != nil {
				if err := c.prepare(&n); err != nil {
					return Graph{}, err
				}
			}
		}
		if def.Join != nil {
			g.Joins[def.ID] = *def.Join
		}
		g.Nodes[def.ID] = n
	}
	for _, edge := range d.Edges {
		n := g.Nodes[edge.From]
		n.Edges = append(n.Edges, edge.Edge)
		g.Nodes[edge.From] = n
	}
	return g, nil
}

func (c *compiler) child(call action.GraphCall, depth int) (*Graph, error) {
	raw, err := call.Resolve(c.snapshot)
	if err != nil {
		return nil, err
	}
	var key [2]string
	if call.Shared != nil {
		key = [2]string{call.Shared.Path, call.Shared.Version}
		if g, ok := c.shared[key]; ok {
			if g == nil {
				return nil, workflow.ErrInvalid
			}
			return g, nil
		}
		// Mark the reference active until its descendants have compiled.
		c.shared[key] = nil
	}
	g, err := c.graph(raw, depth+1)
	if err != nil {
		return nil, err
	}
	if call.Shared != nil {
		c.shared[key] = &g
	}
	return &g, nil
}
