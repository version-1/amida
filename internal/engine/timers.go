package engine

import (
	"context"
	"encoding/json"
	"sync"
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

func (c *checkpoint) wake(now time.Time, free bool) time.Time {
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
	if c.active.counting && c.current().Expired == "" {
		if c.active.caller == nil {
			add(c.State.Remaining)
			add(c.State.GraphRemaining)
		} else {
			add(c.active.caller.Child.Remaining)
			n := c.State.Nodes[c.active.caller.Run.ID]
			add(n.Remaining)
			add(n.ActionRemaining)
		}
	}
	for _, w := range c.current().Pending {
		if w.Phase == Waiting && c.State.Waits[w.Run.ID].Kind == WaitingRecovery {
			consider(now.Add(500 * time.Millisecond))
			continue
		}
		if w.Child != nil || w.Phase == Cancelling {
			continue
		}
		if w.Phase == Ready && free && w.Run.Status == Retrying {
			consider(w.Run.RetryAt)
		}
		if w.Phase == Waiting || c.State.Nodes[w.Run.ID].Status == store.WaitingApproval {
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
	return next
}

func (c *checkpoint) setDeadline(id string, at time.Time) {
	for i, w := range c.current().Pending {
		if w.Run.ID == id {
			c.current().Pending[i].Run.Deadline = at
			return
		}
	}
}

// Enforce outer limits first, even if a reply or retry is ready in the
// same turn. A cancelled worker owns its slot until it acknowledges.
func (s Scheduler) expire(ctx context.Context, c *checkpoint, workers map[string]context.CancelFunc, now time.Time) (bool, error) {
	if c.current().Expired != "" {
		return false, nil
	}
	if c.active.caller == nil && (exhausted(c.State.Remaining) || exhausted(c.State.GraphRemaining)) {
		c.current().Expired = "graph"
		if exhausted(c.State.Remaining) {
			c.current().Expired = "workflow"
		}
		c.current().State.CancelRequested = true
		c.current().cancel("", &Change{})
		return true, s.save(ctx, c, store.Attempt{}, "deadline_expired", nil)
	}
	for i, w := range c.current().Pending {
		id := w.Run.ID
		if w.Phase == Waiting && c.State.Waits[id].Kind == WaitingRecovery {
			continue
		}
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
		human := c.State.Waits[id].Kind == store.HumanApproval
		delete(c.State.Waits, id)
		c.current().Pending[i].Phase = Running
		if n.Remaining != nil {
			c.setDeadline(id, now.Add(*n.Remaining))
		}
		result := Result{At: now, Error: class}
		change := c.current().finish(s.Graph, id, result, backoffExpired)
		if change.Copies > 0 {
			var paths []string
			if err := s.prepare(ctx, c, w, change, &paths); err != nil {
				return true, err
			}
		}
		n.Status = string(change.State.Run.Status)
		c.State.Nodes[id] = n
		if human {
			a.Status = n.Status
			a.Result, _ = json.Marshal(result)
			return true, s.save(ctx, c, a, "human_expired", change.Events)
		}
		return true, s.save(ctx, c, a, "deadline_expired", change.Events)
	}
	return false, nil
}

func (s Scheduler) recover(ctx context.Context, c *checkpoint, workers map[string]context.CancelFunc, checked map[string]bool, done chan<- Notification, group *sync.WaitGroup) (Notification, bool) {
	for _, w := range c.current().Pending {
		if w.Child != nil || (w.Phase != Running && w.Phase != Cancelling) {
			continue
		}
		a := c.latest(w.Run.ID)
		if checked[a.ID] || workers[a.ID] != nil {
			continue
		}
		checked[a.ID] = true
		path, _ := s.path(c, w)
		job := Dispatch{Node: s.Graph.Nodes[w.Run.NodeID], Work: w, ID: a.ID, Workspace: path, State: c.current().State}
		child, cancel := c.invocationContext(ctx, job, done)
		r, monitor := s.Reconcile(child, job)
		if monitor != nil {
			workers[a.ID] = cancel
			watch(ctx, group, done, job, monitor)
			// The previous daemon's approval requests cannot be answered on
			// this connection. New ones arrive through the monitor.
			if count := c.State.Nodes[w.Run.ID].Approvals; count > 0 && w.Phase == Running {
				return Notification{RunID: w.Run.ID, AttemptID: a.ID, approvalDelta: -count}, true
			}
			return Notification{}, true
		}
		cancel()
		if r != nil {
			return Notification{RunID: w.Run.ID, AttemptID: a.ID, Response: *r}, true
		}
		return Notification{}, true
	}
	return Notification{}, false
}

func (c *checkpoint) workerContext(ctx context.Context, id string) (context.Context, context.CancelFunc) {
	limit := c.limit(id)
	if limit == nil {
		return context.WithCancel(ctx)
	}
	// The scheduler cancels at the measured deadline. A fixed context timer
	// would keep running during a Codex approval.
	child, cancel := context.WithCancel(ctx)
	return workerDeadline{child, c.State.MeasuredAt.Add(*limit)}, cancel
}

type workerDeadline struct {
	context.Context
	end time.Time
}

func (w workerDeadline) Deadline() (time.Time, bool) {
	if parent, ok := w.Context.Deadline(); ok && parent.Before(w.end) {
		return parent, true
	}
	return w.end, true
}
