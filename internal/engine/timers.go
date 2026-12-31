package engine

import (
	"context"
	"time"

	"github.com/version-1/amida/internal/store"
)

func budget(d time.Duration) *time.Duration {
	if d <= 0 {
		return nil
	}
	return &d
}

func exhausted(d *time.Duration) bool { return d != nil && *d <= 0 }

func debit(d *time.Duration, elapsed time.Duration) {
	if d != nil {
		*d = max(0, *d-elapsed)
	}
}

// Charge the interval under the phases saved at its start. Downtime counts
// exactly like uptime, including retry backoff and queued resumptions.
func (c *checkpoint) measure(g Graph, now time.Time) {
	state := &c.State
	if state.MeasuredAt.IsZero() {
		state.MeasuredAt = now
		if state.Remaining == nil {
			state.Remaining = budget(g.WorkflowTimeout)
		}
		if state.GraphRemaining == nil {
			state.GraphRemaining = budget(g.Timeout)
		}
	}
	elapsed := max(0, now.Sub(state.MeasuredAt))
	if now.After(state.MeasuredAt) {
		state.MeasuredAt = now
	}
	c.counting = g.IncludeHumanWait
	for _, w := range c.graph.Pending {
		if w.Phase == Waiting && !g.IncludeHumanWait {
			continue
		}
		c.counting = true
		n := state.Nodes[w.Run.ID]
		debit(n.Remaining, elapsed)
		if w.Phase == Running || w.Phase == Waiting || c.resuming(w) {
			debit(n.ActionRemaining, elapsed)
		}
	}
	if c.counting {
		debit(state.Remaining, elapsed)
		debit(state.GraphRemaining, elapsed)
	}
	c.includeWait = g.IncludeHumanWait
}

func (c *checkpoint) resuming(w Work) bool {
	_, ok := c.State.Waits[w.Run.ID]
	return w.Phase == Ready && ok
}

func (c *checkpoint) startTimers(n Node, w Work, now time.Time) {
	if c.State.MeasuredAt.IsZero() {
		c.State.MeasuredAt = now
	}
	if c.State.Nodes == nil {
		c.State.Nodes = map[string]store.NodeState{}
	}
	node := c.State.Nodes[w.Run.ID]
	if node.Remaining == nil {
		node.Remaining = budget(n.Timeout)
	}
	if _, resume := c.State.Waits[w.Run.ID]; !resume {
		node.ActionRemaining = budget(n.ActionTimeout)
	}
	c.State.Nodes[w.Run.ID] = node
}

func (c *checkpoint) wake(now time.Time, free bool) <-chan time.Time {
	var next time.Time
	consider := func(at time.Time) {
		if !at.IsZero() && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	add := func(d *time.Duration) {
		if d != nil && *d > 0 {
			consider(now.Add(*d))
		}
	}
	if c.counting && c.graph.Expired == "" {
		add(c.State.Remaining)
		add(c.State.GraphRemaining)
	}
	for _, w := range c.graph.Pending {
		if w.Phase == Cancelling {
			continue
		}
		if w.Phase == Ready && free && w.Run.Status == Retrying {
			consider(w.Run.RetryAt)
		}
		if w.Phase == Waiting {
			if end := c.State.Waits[w.Run.ID].Deadline; end != nil {
				consider(*end)
			}
			if !c.includeWait {
				continue
			}
		}
		n := c.State.Nodes[w.Run.ID]
		add(n.Remaining)
		if w.Phase != Ready || c.resuming(w) {
			add(n.ActionRemaining)
		}
	}
	if next.IsZero() {
		return nil
	}
	return time.After(time.Until(next))
}

func (c *checkpoint) setDeadline(id string, at time.Time) {
	for i, w := range c.graph.Pending {
		if w.Run.ID == id {
			c.graph.Pending[i].Run.Deadline = at
			return
		}
	}
}

// Enforce outer limits first, even if a reply or retry is ready in the
// same turn. A cancelled worker owns its slot until it acknowledges.
func (s Scheduler) expire(ctx context.Context, c *checkpoint, workers map[string]context.CancelFunc, now time.Time) (bool, error) {
	if c.graph.Expired != "" {
		return false, nil
	}
	if exhausted(c.State.Remaining) || exhausted(c.State.GraphRemaining) {
		c.graph.Expired = "graph"
		if exhausted(c.State.Remaining) {
			c.graph.Expired = "workflow"
		}
		c.graph.State.CancelRequested = true
		c.graph.cancel("", &Change{})
		return true, s.save(ctx, c, store.Attempt{}, "deadline_expired", nil)
	}
	for i, w := range c.graph.Pending {
		id := w.Run.ID
		n := c.State.Nodes[id]
		class := ErrorClass("")
		if exhausted(n.Remaining) || ((w.Phase != Ready || c.resuming(w)) && exhausted(n.ActionRemaining)) {
			class = Timeout
		} else if end := c.State.Waits[id].Deadline; w.Phase == Waiting && end != nil && !now.Before(*end) {
			class = WaitTimeout
		}
		if class == "" || w.Phase == Cancelling {
			continue
		}
		a := c.latest(id)
		if w.Phase == Running {
			if cancel := workers[a.ID]; cancel != nil {
				cancel()
			}
			continue
		}
		// A queued or waiting invocation has already released its worker.
		backoffExpired := w.Phase == Ready && w.Run.Status == Retrying && !c.resuming(w)
		delete(c.State.Waits, id)
		c.graph.Pending[i].Phase = Running
		if n.Remaining != nil {
			c.setDeadline(id, now.Add(*n.Remaining))
		}
		change := c.graph.finish(s.Graph, id, Result{At: now, Error: class}, backoffExpired)
		if change.Copies > 0 {
			var paths []string
			if err := s.prepare(ctx, c, w, change, &paths); err != nil {
				return true, err
			}
		}
		n.Status = string(change.State.Run.Status)
		c.State.Nodes[id] = n
		return true, s.save(ctx, c, a, "deadline_expired", change.Events)
	}
	return false, nil
}

func (s Scheduler) recover(ctx context.Context, c *checkpoint, workers map[string]context.CancelFunc, checked map[string]bool) Notification {
	for _, w := range c.graph.Pending {
		if w.Phase != Running && w.Phase != Cancelling {
			continue
		}
		a := c.latest(w.Run.ID)
		if checked[a.ID] || workers[a.ID] != nil {
			continue
		}
		checked[a.ID] = true
		if r := s.Reconcile(ctx, a); r != nil {
			return Notification{RunID: w.Run.ID, AttemptID: a.ID, Response: *r}
		}
	}
	return Notification{}
}

func (c *checkpoint) workerContext(ctx context.Context, id string) (context.Context, context.CancelFunc) {
	n := c.State.Nodes[id]
	var limit *time.Duration
	for _, d := range []*time.Duration{c.State.Remaining, c.State.GraphRemaining, n.Remaining, n.ActionRemaining} {
		if d != nil && (limit == nil || *d < *limit) {
			limit = d
		}
	}
	if limit == nil {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, c.State.MeasuredAt.Add(*limit))
}
