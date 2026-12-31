package engine

import (
	"slices"
	"strconv"
	"time"

	"github.com/version-1/amida/internal/workflow"
)

// Graph is fixed for a run. Joins are keyed by target Node ID.
type Graph struct {
	Start            string
	Input, Output    *workflow.Schema
	Publish          workflow.Bindings
	Nodes            map[string]Node
	Joins            map[string]Join
	MaxNodeRuns      int
	MaxParallel      int
	WorkflowTimeout  time.Duration
	Timeout          time.Duration
	IncludeHumanWait bool
}

type WorkStatus string

const (
	Ready      WorkStatus = "ready"
	Running    WorkStatus = "running"
	Waiting    WorkStatus = "waiting"
	Cancelling WorkStatus = "cancelling"
)

// Path is immutable. Only frames with multiple matches change the workspace.
type Work struct {
	Child *ChildRun `json:",omitempty"`
	Run   Run
	Path  []Branch
	Phase WorkStatus
}

// WorkspaceBranch identifies the copy to use, or reports the Graph root.
func (w Work) WorkspaceBranch() (Branch, bool) {
	for i := len(w.Path) - 1; i >= 0; i-- {
		if w.Path[i].Count > 1 {
			return w.Path[i], true
		}
	}
	return Branch{}, false
}

// GraphRun belongs to the serial scheduler. Persist it with each change.
// State.Run holds the last decision, while Pending includes all live work.
type GraphRun struct {
	UserCancelled bool `json:",omitempty"`
	State         State
	Pending       []Work
	Forks         map[string]*Fork
	Started       int
	LimitExceeded bool
	Expired       string
}

func StartGraph(id, start string, input any) *GraphRun {
	g := &GraphRun{State: State{GraphRunID: id, Input: input}, Forks: make(map[string]*Fork)}
	g.enqueue(Destination{NodeID: start}, nil)
	return g
}

func (g *GraphRun) enqueue(d Destination, path []Branch) {
	g.Started++
	id := g.State.GraphRunID + "/" + strconv.Itoa(g.Started)
	g.Pending = append(g.Pending, Work{Run: Run{ID: id, Destination: d}, Phase: Ready, Path: path})
}

// Take reserves the first eligible item. The caller controls available slots.
func (g *GraphRun) Take(now time.Time) (Work, bool) {
	for i := range g.Pending {
		w := &g.Pending[i]
		if w.Phase == Ready && (w.Run.Status != Retrying || !now.Before(w.Run.RetryAt)) {
			w.Phase = Running
			return *w, true
		}
	}
	return Work{}, false
}

// SetWaiting releases a slot for a human wait or queues its resumption.
func (g *GraphRun) SetWaiting(id string, waiting bool) {
	for i, w := range g.Pending {
		if w.Run.ID != id {
			continue
		}
		if waiting && w.Phase == Running {
			g.Pending[i].Phase = Waiting
		}
		if !waiting && w.Phase == Waiting {
			w.Phase = Ready
			g.Pending = append(slices.Delete(g.Pending, i, i+1), w)
		}
		return
	}
}

// Change describes scheduler effects. Prepare copies before dispatching children.
// Running cancellations stay pending until acknowledged.
type Change struct {
	Decision
	ForkID  string
	Copies  int
	Cancel  []string
	Skipped []SkippedJoin
}

func (g *GraphRun) Outcome() Status {
	if len(g.Pending) > 0 {
		return ""
	}
	if g.UserCancelled {
		return "cancelled"
	}
	if g.Expired != "" || g.LimitExceeded || g.State.HasFailure() {
		return Failed
	}
	return Succeeded
}

// Complete consumes a scheduler-verified attempt or cancellation acknowledgement.
// The scheduler filters stale attempt IDs before calling, as for Decide.
func (g *GraphRun) Complete(graph Graph, id string, result Result) Change {
	return g.finish(graph, id, result, false)
}

func (g *GraphRun) finish(graph Graph, id string, result Result, backoffExpired bool) Change {
	for i, w := range g.Pending {
		if w.Run.ID != id || (w.Phase != Running && w.Phase != Cancelling) {
			continue
		}
		g.Pending = slices.Delete(g.Pending, i, i+1)
		var c Change
		if w.Phase == Running {
			g.State.Run = w.Run
			node := graph.Nodes[w.Run.NodeID]
			if backoffExpired {
				// No new invocation took place while the retry was queued.
				c.State = g.State
				c.State.Run.RetryAt = time.Time{}
				c.fail(node, Timeout)
				if !c.State.CancelRequested {
					c.route(node)
				}
			} else {
				c.Decision = Decide(node, g.State, result)
			}
			g.State = c.State
			switch {
			case c.State.Run.Status == Retrying:
				w.Run, w.Phase = c.State.Run, Ready
				g.Pending = append(g.Pending, w)
			case c.State.CancelRequested || c.State.ConditionFailed:
				g.cancel("", &c)
			default:
				g.route(graph, w, &c)
			}
		}
		g.settle(&c)
		return c
	}
	return Change{}
}

func (g *GraphRun) cancel(forkID string, c *Change) {
	kept := g.Pending[:0]
	for _, w := range g.Pending {
		if forkID == "" || inFork(w.Path, forkID) {
			if w.Phase == Ready || w.Phase == Waiting {
				continue
			}
			if w.Phase == Running {
				w.Phase = Cancelling
				c.Cancel = append(c.Cancel, w.Run.ID)
			}
		}
		kept = append(kept, w)
	}
	clear(g.Pending[len(kept):])
	g.Pending = kept
}
