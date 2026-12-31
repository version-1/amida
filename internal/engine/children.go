package engine

import (
	"context"
	"errors"
	"time"

	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
)

// ChildRun and its caller are committed in one Workflow checkpoint. The
// caller's attempt owns the child until its result is consumed.
type ChildRun struct {
	Run       *GraphRun
	Root      string
	Remaining *time.Duration
	Failure   ErrorClass
}

type frame struct {
	Scheduler
	run      *GraphRun
	caller   *Work
	parent   *frame
	counting bool
}

func (c *checkpoint) current() *GraphRun {
	if c.active != nil {
		return c.active.run
	}
	return &c.graph
}

func (c *checkpoint) frames(s Scheduler, now time.Time) ([]*frame, error) {
	var frames []*frame
	elapsed := max(0, now.Sub(c.State.MeasuredAt))
	if c.State.MeasuredAt.IsZero() {
		elapsed = 0
		if c.State.Remaining == nil {
			c.State.Remaining = budget(s.Graph.WorkflowTimeout)
		}
		if c.State.GraphRemaining == nil {
			c.State.GraphRemaining = budget(s.Graph.Timeout)
		}
	}
	if now.After(c.State.MeasuredAt) {
		c.State.MeasuredAt = now
	}
	c.includeWait = s.Graph.IncludeHumanWait
	var visit func(*frame) error
	visit = func(f *frame) error {
		frames = append(frames, f)
		f.counting = c.includeWait
		for i := range f.run.Pending {
			w := &f.run.Pending[i]
			if w.Child != nil {
				def := f.Graph.Nodes[w.Run.NodeID].Child
				if def == nil {
					return errors.New("child definition missing from snapshot")
				}
				sub := f.Scheduler
				sub.Graph, sub.Root = *def, w.Child.Root
				child := &frame{Scheduler: sub, run: w.Child.Run, parent: f, caller: w}
				if err := visit(child); err != nil {
					return err
				}
				if !child.counting && child.run.Outcome() == "" {
					continue
				}
			} else if (w.Phase == Waiting || c.State.Nodes[w.Run.ID].Status == store.WaitingApproval) && !c.includeWait {
				continue
			}
			f.counting = true
			n := c.State.Nodes[w.Run.ID]
			debit(n.Remaining, elapsed)
			if w.Phase == Running || w.Phase == Waiting || c.resuming(*w) {
				debit(n.ActionRemaining, elapsed)
			}
		}
		if f.counting {
			if f.caller == nil {
				debit(c.State.Remaining, elapsed)
				debit(c.State.GraphRemaining, elapsed)
			} else {
				debit(f.caller.Child.Remaining, elapsed)
			}
		}
		return nil
	}
	err := visit(&frame{Scheduler: s, run: &c.graph})
	return frames, err
}

func (s Scheduler) startChild(ctx context.Context, job Dispatch) (*ChildRun, error) {
	n := job.Node
	child := &ChildRun{Root: job.Workspace, Remaining: budget(n.Child.Timeout)}
	st := job.State
	values, err := workflow.NewValues(st.GraphRunID, st.Input, s.Graph.Input, st.Successes)
	if err != nil {
		return nil, err
	}
	input, err := values.NodeInput(n.Input, n.InputSchema, nil)
	if err != nil || n.Child.Input.Validate(input) != nil {
		child.Failure = Validation
		child.Run = &GraphRun{}
		return child, nil
	}
	if n.Isolated {
		if s.Isolate == nil {
			return nil, errors.New("missing isolated workspace provider")
		}
		path, err := s.Isolate(ctx, job.Workspace)
		if err != nil {
			return nil, err
		}
		if path == "" || path == job.Workspace {
			return nil, errors.New("invalid isolated workspace")
		}
		child.Root = path
	}
	child.Run = StartGraph(job.ID, n.Child.Start, input)
	return child, nil
}

func (f *frame) result() Result {
	child := f.caller.Child
	if child.Failure != "" {
		return Result{Error: child.Failure}
	}
	if f.run.Expired != "" {
		return Result{Error: Timeout}
	}
	if f.run.Outcome() != Succeeded {
		return Result{Error: Execution}
	}
	st := f.run.State
	v, err := workflow.NewValues(st.GraphRunID, st.Input, f.Graph.Input, st.Successes)
	if err != nil {
		return Result{Error: Validation}
	}
	output, err := v.Publish(f.Graph.Publish, f.Graph.Output)
	if err != nil {
		return Result{Error: Validation}
	}
	return Result{Output: output}
}

// Advance children before admitting new work. Only this path can finish
// a call, including after a restart between child and caller completion.
func (f *frame) advance(ctx context.Context, c *checkpoint, workers map[string]context.CancelFunc, now time.Time, copies map[string][]string) (bool, error) {
	c.active = f
	if changed, err := f.applyRecovery(ctx, c, now, copies); changed {
		return true, err
	}
	if f.caller != nil {
		w := f.caller
		n := c.State.Nodes[w.Run.ID]
		if f.run.Outcome() != "" {
			note := Notification{RunID: w.Run.ID, AttemptID: c.latest(w.Run.ID).ID, Response: Response{Result: f.result()}}
			c.active = f.parent
			w.Child = nil
			paths := copies[note.AttemptID]
			err := f.parent.accept(ctx, c, &note, &paths, false)
			if errors.Is(err, store.ErrRunConflict) {
				copies[note.AttemptID] = paths
			} else {
				delete(copies, note.AttemptID)
			}
			return true, err
		}
		if f.run.Expired == "" && (w.Phase == Cancelling || exhausted(n.Remaining) || exhausted(n.ActionRemaining) || exhausted(w.Child.Remaining)) {
			f.run.Expired = "graph"
			f.run.State.CancelRequested = true
			f.run.cancel("", &Change{})
			return true, f.save(ctx, c, store.Attempt{}, "deadline_expired", nil)
		}
	}
	return f.expire(ctx, c, workers, now)
}

func (c *checkpoint) limit(id string) *time.Duration {
	var limit *time.Duration
	consider := func(d *time.Duration) {
		if d != nil && (limit == nil || *d < *limit) {
			limit = d
		}
	}
	consider(c.State.Remaining)
	consider(c.State.GraphRemaining)
	for f := c.active; ; f = f.parent {
		n := c.State.Nodes[id]
		consider(n.Remaining)
		consider(n.ActionRemaining)
		if f == nil || f.caller == nil {
			break
		}
		consider(f.caller.Child.Remaining)
		id = f.caller.Run.ID
	}
	return limit
}
