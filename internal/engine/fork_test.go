package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

func edges(ids ...string) Node {
	var n Node
	for _, id := range ids {
		n.Edges = append(n.Edges, Edge{To: id})
	}
	return n
}

func diamond(kind JoinType) Graph {
	return Graph{Nodes: map[string]Node{"start": edges("b", "a"), "a": edges("join"), "b": edges("join")},
		Joins: map[string]Join{"join": {Fork: "start", Type: kind}}}
}

func take(t *testing.T, g *GraphRun, id string) Work {
	t.Helper()
	w, ok := g.Take(time.Time{})
	if !ok || w.Run.NodeID != id {
		t.Fatalf("want %s, got %+v, pending %+v", id, w, g.Pending)
	}
	return w
}

func finish(t *testing.T, g *GraphRun, graph Graph, id string) Change {
	t.Helper()
	return g.Complete(graph, take(t, g, id).Run.ID, Result{})
}

func TestAllReadyOrder(t *testing.T) {
	for _, order := range [][]string{{"b", "a"}, {"a", "b"}} {
		graph := diamond("")
		n := edges(order...)
		n.Edges = append(n.Edges, Edge{To: "ignored", Condition: &workflow.Condition{Ref: "${nodes.start.output}", Op: "eq", Value: false}})
		graph.Nodes["start"] = n
		graph.Nodes["a"] = edges("later")
		graph.Nodes["later"] = edges("join")
		g := StartGraph("run", "start", nil)
		c := g.Complete(graph, take(t, g, "start").Run.ID, Result{Output: true})
		if c.Copies != 2 || len(g.Pending) != 2 {
			t.Fatal(c, g.Pending)
		}
		finish(t, g, graph, "a")
		finish(t, g, graph, "b")
		if len(g.Pending) != 1 || g.Outcome() != "" {
			t.Fatal(g)
		}
		finish(t, g, graph, "later")
		if len(g.Pending) != 1 || len(g.Pending[0].Path) != 0 {
			t.Fatal(g)
		}
		finish(t, g, graph, "join")
		if g.Outcome() != Succeeded || len(g.Forks) != 0 {
			t.Fatal(g)
		}
	}
}

func TestAllUnreachable(t *testing.T) {
	for _, stop := range []string{"a", "b"} {
		graph := diamond(All)
		graph.Nodes[stop] = Node{}
		g := StartGraph("run", "start", nil)
		c := finish(t, g, graph, "start")
		for _, id := range []string{"a", "b"} {
			got := finish(t, g, graph, id)
			if id == stop && !slices.Equal(got.Skipped, []SkippedJoin{{c.ForkID, "join"}}) {
				t.Fatal(got)
			}
			if id != stop && len(got.Skipped) > 0 {
				t.Fatal(got)
			}
		}
		if g.Outcome() != Succeeded || g.Started != 3 {
			t.Fatal(g)
		}
	}
}

func TestSingleMatchKeepsParent(t *testing.T) {
	graph := diamond(All)
	graph.Nodes["start"] = Node{Edges: []Edge{{To: "a"}, {To: "b", Trigger: Failure}}}
	g := StartGraph("run", "start", nil)
	c := finish(t, g, graph, "start")
	a := take(t, g, "a")
	if _, copied := a.WorkspaceBranch(); copied || c.Copies != 0 {
		t.Fatal(a, c)
	}
	g.Complete(graph, a.Run.ID, Result{})
	finish(t, g, graph, "join")
	if g.Outcome() != Succeeded {
		t.Fatal(g)
	}
}

func TestAnyOverlappingIterations(t *testing.T) {
	graph := diamond(Any)
	graph.Nodes["join"] = edges("start")
	g := StartGraph("run", "start", nil)
	first := finish(t, g, graph, "start")
	finish(t, g, graph, "a")
	late := take(t, g, "b")
	finish(t, g, graph, "join")
	second := finish(t, g, graph, "start")
	g.Complete(graph, late.Run.ID, Result{})
	if first.ForkID == second.ForkID || len(g.Pending) != 2 {
		t.Fatal(g)
	}
	finish(t, g, graph, "a")
	finish(t, g, graph, "b")
	if len(g.Pending) != 1 || g.Pending[0].Run.NodeID != "join" {
		t.Fatal(g)
	}
}

func TestDirectAnyCancel(t *testing.T) {
	graph := diamond(Any)
	graph.Joins["join"] = Join{Fork: "start", Type: Any, Remaining: CancelRemaining}
	graph.Nodes["start"] = edges("z", "join", "a")
	g := StartGraph("run", "start", nil)
	finish(t, g, graph, "start")
	finish(t, g, graph, "join")
	if g.Outcome() != Succeeded {
		t.Fatal(g)
	}
}

func TestAnyCancelSameTargetRecoveryOrder(t *testing.T) {
	for _, first := range []bool{true, false} {
		graph := Graph{
			Nodes: map[string]Node{
				"test": {Edges: []Edge{{To: "fix", Trigger: Failure}, {To: "join", Trigger: Success}}},
				"fix":  {Edges: []Edge{{To: "test", Recovery: first}, {To: "test", Recovery: !first}}},
			},
			Joins: map[string]Join{"join": {Fork: "fix", Type: Any, Remaining: CancelRemaining}},
		}
		g := StartGraph("run", "test", nil)
		g.Complete(graph, take(t, g, "test").Run.ID, Result{Error: Execution})
		finish(t, g, graph, "fix")
		if len(g.Pending) != 2 {
			t.Fatal(g)
		}
		finish(t, g, graph, "test")
		finish(t, g, graph, "join")
		if g.Outcome() != Succeeded {
			t.Fatal(first, g)
		}
	}
}

func TestNestedWorkspaces(t *testing.T) {
	root, err := workspace.Create(t.TempDir(), "instance", "run")
	if err != nil {
		t.Fatal(err)
	}
	graph := diamond(All)
	graph.Nodes["a"] = edges("x", "y")
	graph.Nodes["x"] = edges("inner")
	graph.Nodes["y"] = edges("inner")
	graph.Nodes["inner"] = edges("join")
	graph.Joins["inner"] = Join{Fork: "a"}
	g := StartGraph("run", "start", nil)
	outer := finish(t, g, graph, "start")
	branches, err := root.Fork(outer.ForkID, outer.Copies)
	if err != nil {
		t.Fatal(err)
	}
	inner := finish(t, g, graph, "a")
	children, err := branches[0].Fork(inner.ForkID, inner.Copies)
	if err != nil {
		t.Fatal(err)
	}
	finish(t, g, graph, "b")
	for i, id := range []string{"x", "y"} {
		w := take(t, g, id)
		if !slices.Equal(w.Path, []Branch{{outer.ForkID, 0, 2}, {inner.ForkID, i, 2}}) {
			t.Fatal(w)
		}
		g.Complete(graph, w.Run.ID, Result{})
	}
	w := take(t, g, "inner")
	parent, err := children[1].Join(inner.ForkID)
	if err != nil || parent.Path() != branches[0].Path() || !slices.Equal(w.Path, []Branch{{outer.ForkID, 0, 2}}) {
		t.Fatal(w, err)
	}
	g.Complete(graph, w.Run.ID, Result{})
	back, err := parent.Join(outer.ForkID)
	if err != nil || back.Path() != root.Path() || len(take(t, g, "join").Path) != 0 {
		t.Fatal(err, g)
	}
}

func TestAnyLateAndEach(t *testing.T) {
	for _, kind := range []JoinType{Any, Each} {
		graph := diamond(kind)
		g := StartGraph("run", "start", nil)
		finish(t, g, graph, "start")
		a, b := take(t, g, "a"), take(t, g, "b")
		g.Complete(graph, b.Run.ID, Result{})
		finish(t, g, graph, "join")
		if g.Outcome() != "" {
			t.Fatal(g)
		}
		g.Complete(graph, a.Run.ID, Result{})
		if kind == Each {
			finish(t, g, graph, "join")
		}
		if g.Outcome() != Succeeded {
			t.Fatal(g)
		}
	}
}

func TestAnyWaitThenRequiredFailure(t *testing.T) {
	graph := diamond(Any)
	g := StartGraph("run", "start", nil)
	finish(t, g, graph, "start")
	a, b := take(t, g, "a"), take(t, g, "b")
	g.SetWaiting(b.Run.ID, true)
	g.Complete(graph, a.Run.ID, Result{})
	finish(t, g, graph, "join")
	if _, ok := g.Take(time.Time{}); ok || g.Outcome() != "" {
		t.Fatal(g)
	}
	g.SetWaiting(b.Run.ID, false)
	g.Complete(graph, take(t, g, "b").Run.ID, Result{Error: Execution})
	if g.Outcome() != Failed || !g.State.Failures[b.Run.ID].Required {
		t.Fatal(g)
	}
}

func TestAnyCancel(t *testing.T) {
	graph := diamond(Any)
	graph.Joins["join"] = Join{Fork: "start", Type: Any, Remaining: CancelRemaining}
	graph.Nodes["start"] = edges("a", "b", "c", "d")
	g := StartGraph("run", "start", nil)
	finish(t, g, graph, "start")
	a, b := take(t, g, "a"), take(t, g, "b")
	g.SetWaiting(take(t, g, "c").Run.ID, true)
	c := g.Complete(graph, a.Run.ID, Result{})
	if !slices.Equal(c.Cancel, []string{b.Run.ID}) || len(g.Pending) != 2 {
		t.Fatal(c, g)
	}
	finish(t, g, graph, "join")
	if g.Outcome() != "" {
		t.Fatal(g)
	}
	g.Complete(graph, b.Run.ID, Result{Error: Execution})
	if g.Outcome() != Succeeded || len(g.State.Failures) != 0 {
		t.Fatal(g)
	}
}

func TestLoopLimitAndRetry(t *testing.T) {
	graph := diamond(All)
	graph.Nodes["join"] = edges("start")
	graph.MaxNodeRuns = 8
	n := graph.Nodes["a"]
	n.Retry = RetryPolicy{MaxAttempts: 2, IntervalMS: 10}
	graph.Nodes["a"] = n
	g := StartGraph("run", "start", nil)
	var prev string
	for range 2 {
		c := finish(t, g, graph, "start")
		if c.ForkID == prev {
			t.Fatal(c)
		}
		prev = c.ForkID
		a := take(t, g, "a")
		g.Complete(graph, a.Run.ID, Result{Error: Transient})
		finish(t, g, graph, "b")
		if _, ok := g.Take(time.Time{}); ok || g.Outcome() != "" {
			t.Fatal(g)
		}
		again, ok := g.Take(time.Time{}.Add(10 * time.Millisecond))
		if !ok || again.Run.ID != a.Run.ID {
			t.Fatal(again)
		}
		g.Complete(graph, again.Run.ID, Result{})
		finish(t, g, graph, "join")
	}
	if g.Outcome() != Failed || !g.LimitExceeded || g.Started != 8 {
		t.Fatal(g)
	}
}
