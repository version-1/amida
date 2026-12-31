package engine

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
)

var ErrNotPending = errors.New("human request is not pending")

type HumanRequest struct {
	ID       uuid.UUID
	NodeID   string
	Prompt   string
	Input    *action.HumanInput
	Deadline *time.Time
}

type answer struct {
	id       uuid.UUID
	response action.HumanResponse
	result   chan error
}

// HumanInbox belongs to one running scheduler. Only the scheduler commits
// answers, after checking deadlines and before acknowledging the caller.
type HumanInbox struct {
	started atomic.Bool
	answers chan answer
	done    chan struct{}
}

func NewHumanInbox() *HumanInbox {
	return &HumanInbox{answers: make(chan answer), done: make(chan struct{})}
}

func (h *HumanInbox) Respond(ctx context.Context, id uuid.UUID, approved bool) error {
	return h.Reply(ctx, id, action.HumanResponse{Approved: &approved})
}

func (h *HumanInbox) Reply(ctx context.Context, id uuid.UUID, response action.HumanResponse) error {
	a := answer{id, response, make(chan error, 1)}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-h.done:
		return ErrNotPending
	case h.answers <- a:
	}
	select {
	case err := <-a.result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s Scheduler) HumanRequests(ctx context.Context) ([]HumanRequest, error) {
	snap, err := s.Store.ReadRun(ctx, s.Key)
	if err != nil {
		return nil, err
	}
	var g GraphRun
	if err = json.Unmarshal(snap.State.Data, &g); err != nil {
		return nil, err
	}
	requests := []HumanRequest{}
	c := checkpoint{Snapshot: snap}
	pending := g.Pending
	for len(pending) > 0 {
		w := pending[0]
		pending = pending[1:]
		if w.Child != nil {
			pending = append(pending, w.Child.Run.Pending...)
			continue
		}
		id := w.Run.ID
		wait := snap.State.Waits[id]
		if w.Phase != Waiting || wait.Kind != store.HumanApproval || (wait.Deadline != nil && !time.Now().Before(*wait.Deadline)) {
			continue
		}
		var h action.Human
		if err = json.Unmarshal(wait.Data, &h); err != nil {
			return nil, err
		}
		requestID, err := uuid.Parse(c.latest(id).ID)
		if err != nil {
			return nil, err
		}
		requests = append(requests, HumanRequest{requestID, w.Run.NodeID, h.Prompt, h.Input, wait.Deadline})
	}
	return requests, nil
}

// A crash after reservation but before saving the wait is safe to replay.
// Creating the prompt has no external side effects.
func (s Scheduler) humanWait(c *checkpoint) Notification {
	for _, w := range c.current().Pending {
		node := s.Graph.Nodes[w.Run.NodeID]
		h := node.Human
		if h == nil || (w.Phase != Running && w.Phase != Cancelling) {
			continue
		}
		n := Notification{RunID: w.Run.ID, AttemptID: c.latest(w.Run.ID).ID}
		if w.Phase == Cancelling {
			return n
		}
		state := c.current().State
		values, err := workflow.NewValues(state.GraphRunID, state.Input, s.Graph.Input, state.Successes)
		if err == nil {
			// A Human prompt is static. Never resolve or persist secrets for display.
			_, err = values.NodeInput(node.Input, node.InputSchema, nil)
		}
		if err != nil || h.Validate() != nil {
			n.Result.Error = Validation
		} else {
			data, _ := json.Marshal(h)
			n.Wait = &store.WaitState{Kind: store.HumanApproval, Data: data}
		}
		return n
	}
	return Notification{}
}

func (s Scheduler) respond(ctx context.Context, c *checkpoint, a answer, copies *[]string) error {
	for i, w := range c.current().Pending {
		id := w.Run.ID
		attempt := c.latest(id)
		if w.Phase != Waiting || c.State.Waits[id].Kind != store.HumanApproval || attempt.ID != a.id.String() {
			continue
		}
		var h action.Human
		if err := json.Unmarshal(c.State.Waits[id].Data, &h); err != nil {
			return err
		}
		output, err := h.Output(a.response)
		if err != nil || s.Graph.Nodes[w.Run.NodeID].Output.Validate(output) != nil {
			return workflow.ErrInvalid
		}
		delete(c.State.Waits, id)
		c.current().Pending[i].Phase = Running
		result := Result{At: c.State.MeasuredAt, Output: output}
		change := c.current().Complete(s.Graph, id, result)
		if change.Copies > 0 {
			if err := s.prepare(ctx, c, w, change, copies); err != nil {
				return err
			}
		}
		attempt.Status = string(change.State.Run.Status)
		attempt.Result, _ = json.Marshal(result)
		return s.save(ctx, c, attempt, "human_responded", change.Events)
	}
	return ErrNotPending
}
