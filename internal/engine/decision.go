package engine

import (
	"maps"
	"slices"
	"time"

	"github.com/version-1/amida/internal/workflow"
)

// Decide consumes a scheduler-accepted completion. The scheduler checks the
// active attempt ID before calling and persists the returned state and events
// together. A retry reuses Run.ID and does not publish a result.
func Decide(node Node, state State, result Result) Decision {
	d := Decision{State: state}
	run := &d.State.Run
	if run.Status == Succeeded || run.Status == Failed {
		return d
	}

	class := classify(node, result)
	if !run.Deadline.IsZero() && !result.At.Before(run.Deadline) {
		class = Timeout
	}
	run.Attempts = append(slices.Clip(run.Attempts), Attempt{At: result.At, Error: class})
	run.RetryAt = time.Time{}
	d.record(Event{Kind: AttemptRecorded, Error: class})

	if !state.CancelRequested && !state.ConditionFailed {
		if delay, ok := node.Retry.delay(class, len(run.Attempts)); ok {
			at := result.At.Add(delay)
			if run.Deadline.IsZero() || at.Before(run.Deadline) {
				run.Status = Retrying
				run.RetryAt = at
				d.record(Event{Kind: RetryScheduled, RetryAt: at})
				return d
			}
		}
	}

	if class == "" {
		d.succeed(result)
	} else {
		d.fail(node, class)
	}
	if !d.State.CancelRequested && !d.State.ConditionFailed {
		d.route(node)
	}
	return d
}

func classify(node Node, result Result) ErrorClass {
	switch result.Error {
	case "":
		if node.Output.Validate(result.Output) != nil {
			return Validation
		}
		return ""
	case Timeout, Transient, RateLimit, Validation, Permission, Execution, WaitTimeout:
		return result.Error
	default:
		return Unknown
	}
}

func (d *Decision) record(e Event) {
	e.RunID = d.State.Run.ID
	e.Attempt = len(d.State.Run.Attempts)
	d.Events = append(d.Events, e)
}

func (d *Decision) fail(node Node, class ErrorClass) {
	s := &d.State
	s.Run.Status = Failed
	s.Failures = maps.Clone(s.Failures)
	if s.Failures == nil {
		s.Failures = make(map[string]FailedRun)
	}
	s.Failures[s.Run.ID] = FailedRun{NodeID: s.Run.NodeID, Required: node.Required == nil || *node.Required}
	d.record(Event{Kind: NodeFailed, Error: class})
	if node.OnFailure == FailFast && !s.CancelRequested {
		s.CancelRequested = true
		d.record(Event{Kind: CancellationRequested})
	}
}

func (d *Decision) succeed(result Result) {
	s := &d.State
	run := &s.Run
	run.Status = Succeeded
	s.Successes = append(slices.Clip(s.Successes), workflow.Success{
		GraphRunID: s.GraphRunID, NodeID: run.NodeID, Output: result.Output, Artifacts: result.Artifacts,
	})
	d.record(Event{Kind: NodeSucceeded})
	f, ok := s.Failures[run.FailureID]
	if run.Recovery && ok && f.NodeID == run.NodeID && f.RecoveredBy == "" {
		f.RecoveredBy = run.ID
		s.Failures = maps.Clone(s.Failures)
		s.Failures[run.FailureID] = f
		d.record(Event{Kind: FailureRecovered, FailureID: run.FailureID})
	}
}

func matches(trigger Trigger, status Status, policy FailurePolicy) bool {
	switch trigger {
	case "":
		return status == Succeeded || policy == Continue
	case Success:
		return status == Succeeded
	case Failure:
		return status == Failed
	case Always:
		return true
	default:
		return false
	}
}

func (d *Decision) route(node Node) {
	s := &d.State
	failureID := s.Run.FailureID
	if s.Run.Status == Failed {
		failureID = s.Run.ID
	} else if s.Failures[failureID].RecoveredBy != "" {
		failureID = ""
	}

	var values *workflow.Values
	for _, edge := range node.Edges {
		if !matches(edge.Trigger, s.Run.Status, node.OnFailure) {
			continue
		}
		if edge.Condition != nil {
			var err error
			if values == nil {
				values, err = workflow.NewValues(s.GraphRunID, s.Input, nil, s.Successes)
			}
			var match bool
			if err == nil {
				match, err = values.Evaluate(edge.Condition)
			}
			if err != nil {
				// No partial fan-out, even when an earlier edge was unconditional.
				d.Next = nil
				d.ConditionError = err
				s.ConditionFailed = true
				d.record(Event{Kind: ConditionFailed, Error: Validation})
				return
			}
			if !match {
				continue
			}
		}
		d.Next = append(d.Next, Destination{NodeID: edge.To, FailureID: failureID, Recovery: edge.Recovery})
	}
}
