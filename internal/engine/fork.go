package engine

import (
	"cmp"
	"maps"
	"slices"
)

type JoinType string

const (
	All  JoinType = "all"
	Any  JoinType = "any"
	Each JoinType = "each"
)

type Remaining string

const (
	KeepRemaining   Remaining = "continue"
	CancelRemaining Remaining = "cancel"
)

type Join struct {
	Fork      string
	Type      JoinType
	Remaining Remaining
}

// Branch indexes the copies returned by Workspace.Fork. A single matched
// edge keeps the parent's workspace even if the source has a named join.
type Branch struct {
	ForkID string
	Index  int
	Count  int
}

type Fork struct {
	Source string
	Count  int
	Joins  map[string]*JoinState
}

type JoinState struct {
	Rule    Join
	Arrived map[int]bool
	Closed  bool
}

type SkippedJoin struct{ ForkID, NodeID string }

func inFork(path []Branch, id string) bool {
	return slices.ContainsFunc(path, func(b Branch) bool { return b.ForkID == id })
}

func (g *GraphRun) open(graph Graph, w Work, c *Change) {
	f := &Fork{Source: w.Run.NodeID, Count: len(c.Next), Joins: make(map[string]*JoinState)}
	for target, j := range graph.Joins {
		if j.Fork == f.Source {
			f.Joins[target] = &JoinState{Rule: j, Arrived: make(map[int]bool)}
		}
	}
	if f.Count < 2 && len(f.Joins) == 0 {
		return
	}
	// A Node Run ID is stable across retries and unique across loop iterations.
	c.ForkID = w.Run.ID
	g.Forks[c.ForkID] = f
	if f.Count > 1 {
		c.Copies = f.Count
	}
}

// Establish the whole batch before applying cancellation, including edges
// that go directly from the fork to an Any join.
func (g *GraphRun) route(graph Graph, w Work, c *Change) {
	if len(c.Next) == 0 {
		return
	}
	g.open(graph, w, c)
	next := slices.Clone(c.Next)
	// Every destination carries the same source failure. For equal targets
	// queue explicit recovery first, even if Any cancels the other attempt.
	slices.SortFunc(next, func(a, b Destination) int {
		if a.NodeID != b.NodeID || a.Recovery == b.Recovery {
			return cmp.Compare(a.NodeID, b.NodeID)
		}
		if a.Recovery {
			return -1
		}
		return 1
	})
	var cancel []string
	for i, d := range next {
		path := w.Path
		if c.ForkID != "" {
			path = append(slices.Clip(path), Branch{c.ForkID, i, len(next)})
		}
		if rule, ok := graph.Joins[d.NodeID]; ok {
			var start bool
			var stop string
			path, start, stop = g.arrive(path, d.NodeID, rule)
			if !start {
				continue
			}
			if stop != "" {
				cancel = append(cancel, stop)
			}
		}
		if graph.MaxNodeRuns > 0 && g.Started >= graph.MaxNodeRuns {
			g.LimitExceeded = true
			g.cancel("", c)
			return
		}
		g.enqueue(d, path)
	}
	for _, id := range cancel {
		g.cancel(id, c)
	}
}

// Match the nearest execution of the named source. Dropping that frame and
// its descendants restores the parent workspace without touching siblings.
func (g *GraphRun) arrive(path []Branch, target string, rule Join) ([]Branch, bool, string) {
	for i := len(path) - 1; i >= 0; i-- {
		b := path[i]
		f := g.Forks[b.ForkID]
		if f.Source != rule.Fork {
			continue
		}
		j := f.Joins[target]
		if j.Closed {
			return nil, false, ""
		}
		j.Arrived[b.Index] = true
		switch rule.Type {
		case Each:
			return path[:i], true, ""
		case Any:
			j.Closed = true
			if rule.Remaining == CancelRemaining {
				return path[:i], true, b.ForkID
			}
		default:
			if len(j.Arrived) < f.Count {
				return nil, false, ""
			}
			j.Closed = true
		}
		return path[:i], true, ""
	}
	return nil, false, ""
}

// Only live descendants can still supply a missing arrival. Multiple inner
// paths can keep one outer branch alive, but count only once towards All.
func (g *GraphRun) settle(c *Change) {
	live := make(map[string]map[int]bool)
	for _, w := range g.Pending {
		if w.Phase == Cancelling {
			continue
		}
		for _, b := range w.Path {
			if live[b.ForkID] == nil {
				live[b.ForkID] = make(map[int]bool)
			}
			live[b.ForkID][b.Index] = true
		}
	}
	for _, id := range slices.Sorted(maps.Keys(g.Forks)) {
		f := g.Forks[id]
		for _, target := range slices.Sorted(maps.Keys(f.Joins)) {
			j := f.Joins[target]
			if j.Closed || j.Rule.Type == Each || j.Rule.Type == Any {
				continue
			}
			for i := range f.Count {
				if !j.Arrived[i] && !live[id][i] {
					j.Closed = true
					c.Skipped = append(c.Skipped, SkippedJoin{id, target})
					break
				}
			}
		}
		if len(live[id]) == 0 {
			delete(g.Forks, id)
		}
	}
}
