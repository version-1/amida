package engine

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/version-1/amida/internal/store"
)

const WaitingRecovery = store.WaitingRecovery

var ErrRecovery = errors.New("recovery decision unavailable")

// Recovery contains only masked evidence. The original prompt and resolved
// inputs must stay with the invocation, never in the user-visible event.
type Recovery struct {
	AttemptID        string   `json:"attemptId"`
	ThreadID         string   `json:"threadId"`
	TurnID           string   `json:"turnId"`
	Stopped          bool     `json:"stopped"`
	InputUnavailable bool     `json:"inputUnavailable,omitempty"`
	Diff             string   `json:"diff"`
	History          []string `json:"history"`
	Decision         string   `json:"decision,omitempty"`
	Impact           string   `json:"impact,omitempty"`
}

func (r Recovery) Wait() (*store.WaitState, error) {
	if r.AttemptID == "" || (r.ThreadID == "" && !r.InputUnavailable) || r.Decision != "" || r.Stopped && r.TurnID == "" {
		return nil, ErrRecovery
	}
	if r.History == nil {
		r.History = []string{}
	}
	data, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return &store.WaitState{Kind: WaitingRecovery, Data: data}, nil
}

// applyRecovery is called by the scheduler owner, including on restart.
// Retry rejoins the normal slot queue. Fail and Cancel never dispatch work.
func (s Scheduler) applyRecovery(ctx context.Context, c *checkpoint, now time.Time, copies map[string][]string) (bool, error) {
	g := c.current()
	for i, w := range g.Pending {
		id := w.Run.ID
		wait := c.State.Waits[id]
		if w.Phase != Waiting || wait.Kind != WaitingRecovery {
			continue
		}
		var r Recovery
		a := c.latest(id)
		if json.Unmarshal(wait.Data, &r) != nil || r.AttemptID != a.ID || a.Status != string(Waiting) {
			return true, ErrRecovery
		}
		if r.Decision == "" {
			continue
		}
		if r.Decision == "retry" {
			if c.graph.UserCancelled || !r.Stopped || r.InputUnavailable || r.TurnID == "" {
				return true, ErrRecovery
			}
			g.SetWaiting(id, false)
			return true, s.save(ctx, c, a, "resume_requested", nil)
		}
		delete(c.State.Waits, id)
		graph := s.Graph
		switch r.Decision {
		case "cancel":
			g.Pending[i].Phase = Cancelling
		case "fail":
			graph.Nodes = maps.Clone(graph.Nodes)
			node := graph.Nodes[w.Run.NodeID]
			node.Retry = RetryPolicy{}
			graph.Nodes[w.Run.NodeID] = node
			g.Pending[i].Phase = Running
		default:
			return true, ErrRecovery
		}
		change := g.Complete(graph, id, Result{Error: Execution, At: now})
		if change.Copies > 0 {
			paths := copies[a.ID]
			if err := s.prepare(ctx, c, w, change, &paths); err != nil {
				return true, err
			}
			copies[a.ID] = paths
		}
		a.Status = "cancelled"
		if r.Decision == "fail" {
			a.Status = string(Failed)
		}
		a.Result = wait.Data
		err := s.save(ctx, c, a, "recovery_applied", change.Events)
		if err == nil {
			delete(copies, a.ID)
		}
		return true, err
	}
	return false, nil
}

func PendingRecovery(s store.Snapshot, node, attempt string) (Recovery, error) {
	h := s.Attempts[node]
	wait := s.State.Waits[node]
	var r Recovery
	if len(h) == 0 || h[len(h)-1].ID != attempt || h[len(h)-1].Status != string(Waiting) ||
		wait.Kind != WaitingRecovery || json.Unmarshal(wait.Data, &r) != nil || r.AttemptID != attempt || r.Decision != "" {
		return Recovery{}, ErrRecovery
	}
	return r, nil
}

// DecideRecovery commits the choice and impact at one event position.
// A concurrent decision must re-read the attempt after a position conflict.
func DecideRecovery(ctx context.Context, db RunStore, key store.RunKey, node, attempt, choice string) (Recovery, error) {
	for {
		snap, err := db.ReadRun(ctx, key)
		if err != nil {
			return Recovery{}, err
		}
		r, err := PendingRecovery(snap, node, attempt)
		if err != nil {
			return Recovery{}, err
		}
		switch choice {
		case "retry":
			var graph struct{ UserCancelled bool }
			if json.Unmarshal(snap.State.Data, &graph) != nil || graph.UserCancelled || !r.Stopped || r.InputUnavailable || r.TurnID == "" {
				return Recovery{}, ErrRecovery
			}
			r.Impact = "Repeat original input in the same thread and workspace; previous external effects may be repeated."
		case "fail":
			r.Impact = "Apply the node failure policy; previous external effects may remain."
		case "cancel":
			r.Impact = "Cancel the node; external effects are unconfirmed and may persist."
		default:
			return Recovery{}, ErrRecovery
		}
		r.Decision = choice
		data, err := json.Marshal(r)
		if err != nil {
			return Recovery{}, err
		}
		snap.State.Waits[node] = store.WaitState{Kind: WaitingRecovery, Data: data}
		err = db.UpdateRun(ctx, key, store.RunUpdate{ExpectedPosition: snap.Position, State: snap.State, Event: store.Event{Kind: "recovery_decided", Payload: data}})
		if errors.Is(err, store.ErrRunConflict) {
			continue
		}
		if err != nil {
			return Recovery{}, err
		}
		return r, nil
	}
}

// InvalidateRetryInput runs before starting the new scheduler. A manual retry
// can be decided or already queued when its in-memory input disappears.
// Preserve the decision event, but require a fresh Fail or Cancel decision.
func InvalidateRetryInput(ctx context.Context, db RunStore, key store.RunKey, snap store.Snapshot, graph GraphRun) error {
	c := checkpoint{Snapshot: snap, graph: graph}
	changed := false
	var visit func(*GraphRun) error
	visit = func(g *GraphRun) error {
		for i := range g.Pending {
			w := &g.Pending[i]
			if w.Child != nil {
				if err := visit(w.Child.Run); err != nil {
					return err
				}
				continue
			}
			id := w.Run.ID
			wait := c.State.Waits[id]
			if wait.Kind != WaitingRecovery {
				continue
			}
			var r Recovery
			if err := json.Unmarshal(wait.Data, &r); err != nil {
				return err
			}
			if !r.Stopped || r.InputUnavailable || (r.Decision != "" && r.Decision != "retry") {
				continue
			}
			r.InputUnavailable = true
			r.Decision, r.Impact = "", ""
			w.Phase = Waiting
			wait.Data, _ = json.Marshal(r)
			c.State.Waits[id] = wait
			changed = true
		}
		return nil
	}
	if err := visit(&c.graph); err != nil {
		return err
	}
	if !changed {
		return nil
	}
	c.syncNodes(nil)
	data, err := json.Marshal(c.graph)
	if err != nil {
		return err
	}
	c.State.Data = data
	return db.UpdateRun(ctx, key, store.RunUpdate{ExpectedPosition: c.Position, State: c.State, Event: store.Event{Kind: "recovery_input_unavailable"}})
}
