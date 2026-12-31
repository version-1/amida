package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/version-1/amida/internal/store"
)

func branchKey(id string, index int) string { return fmt.Sprintf("%s/%d", id, index) }

func (s Scheduler) path(c *checkpoint, w Work) (string, error) {
	if b, ok := w.WorkspaceBranch(); ok {
		path := c.State.Branches[branchKey(b.ForkID, b.Index)].Workspace
		if path == "" {
			return "", errors.New("missing branch workspace")
		}
		return path, nil
	}
	return s.Root, nil
}

func (s Scheduler) prepare(ctx context.Context, c *checkpoint, w Work, change Change, copies *[]string) error {
	if s.Fork == nil {
		return errors.New("missing workspace fork")
	}
	parent, err := s.path(c, w)
	if err != nil {
		return err
	}
	// A position conflict retries this same completion against a new snapshot.
	if *copies == nil {
		*copies, err = s.Fork(ctx, parent, change.ForkID, change.Copies)
		if err != nil {
			return err
		}
	}
	paths := *copies
	if len(paths) != change.Copies {
		return errors.New("incomplete workspace fork")
	}
	if c.State.Branches == nil {
		c.State.Branches = map[string]store.BranchState{}
	}
	seen := map[string]bool{parent: true, "": true}
	for i, path := range paths {
		if seen[path] {
			return errors.New("invalid workspace copy")
		}
		seen[path] = true
		c.State.Branches[branchKey(change.ForkID, i)] = store.BranchState{Workspace: path, Status: "prepared"}
	}
	return nil
}

func (c *checkpoint) syncNodes(a *store.Attempt) {
	state := &c.State
	state.Status = string(c.graph.Outcome())
	if state.Status == "" {
		state.Status = string(Waiting)
	}
	if state.Nodes == nil {
		state.Nodes = map[string]store.NodeState{}
	}
	if a != nil {
		node := state.Nodes[a.NodeRunID]
		node.Status = a.Status
		node.Approvals = 0
		state.Nodes[a.NodeRunID] = node
	}
	live := map[string]bool{}
	var syncGraph func(*GraphRun)
	syncGraph = func(g *GraphRun) {
		for _, w := range g.Pending {
			id := w.Run.ID
			live[id] = true
			if w.Child != nil {
				if w.Child.Run.Outcome() != "" {
					state.Status = store.AttemptRunning
				}
				syncGraph(w.Child.Run)
			} else if w.Phase != Waiting {
				state.Status = store.AttemptRunning
			}
			node := state.Nodes[id]
			node.NodeID = w.Run.NodeID
			node.Status = string(w.Phase)
			if w.Phase == Waiting && state.Waits[id].Kind == WaitingRecovery {
				node.Status = WaitingRecovery
			}
			if w.Phase == Running && node.Approvals > 0 {
				node.Status = store.WaitingApproval
			} else {
				node.Approvals = 0
			}
			// Store keeps the attempt running until cancellation is acknowledged.
			if w.Phase == Cancelling {
				node.Status = store.AttemptRunning
			}
			state.Nodes[id] = node
		}
	}
	syncGraph(&c.graph)
	for id, node := range state.Nodes {
		if !live[id] && (node.Status == string(Ready) || node.Status == string(Waiting) || node.Status == WaitingRecovery) {
			delete(state.Waits, id)
			node.Status = "cancelled"
			state.Nodes[id] = node
		}
	}
}

func (s Scheduler) save(ctx context.Context, c *checkpoint, a store.Attempt, kind string, events []Event) error {
	data, err := json.Marshal(c.graph)
	if err != nil {
		return err
	}
	c.State.Data = data
	attempt := &a
	if kind == "waiting_approval" || kind == "approval_closed" || kind == "resume_requested" || kind == "deadline_expired" || kind == "run_interrupt_requested" {
		attempt = nil
	}
	c.syncNodes(attempt)
	payload, err := json.Marshal(struct {
		RunID, AttemptID string
		Events           []Event
	}{a.NodeRunID, a.ID, events})
	if err != nil {
		return err
	}
	return s.Store.UpdateRun(ctx, s.Key, store.RunUpdate{ExpectedPosition: c.Position, State: c.State, Attempt: attempt, Event: store.Event{Kind: kind, Payload: payload}})
}
