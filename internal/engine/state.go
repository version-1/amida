// Package engine computes transitions from immutable Graph Run snapshots.
// The scheduler owns I/O, attempt identity checks and the creation of new runs.
package engine

import (
	"encoding/json"
	"time"

	"github.com/version-1/amida/internal/action"
	"github.com/version-1/amida/internal/workflow"
)

type FailurePolicy string

const (
	StopBranch FailurePolicy = "stop_branch"
	FailFast   FailurePolicy = "fail_fast"
	Continue   FailurePolicy = "continue"
)

type Trigger string

const (
	Success Trigger = "success"
	Failure Trigger = "failure"
	Always  Trigger = "always"
)

// Node is the fixed definition for the current run, with only outgoing edges.
type Node struct {
	Agent                               *action.AgentPlan
	Human                               *action.Human
	Action                              json.RawMessage
	Local                               action.Definition
	Artifacts                           []action.Export
	Input                               workflow.Bindings
	InputSchema                         *workflow.Schema
	Child                               *Graph
	Isolated                            bool
	Timeout, ActionTimeout, WaitTimeout time.Duration
	Output                              *workflow.Schema
	Retry                               RetryPolicy
	OnFailure                           FailurePolicy
	Required                            *bool
	Edges                               []Edge
}

type Edge struct {
	To        string              `json:"to"`
	Trigger   Trigger             `json:"trigger"`
	Condition *workflow.Condition `json:"condition"`
	Recovery  bool                `json:"recovery"`
}

// Result carries either a successful JSON output or a classified Action error.
// At is supplied by the caller, so replay does not depend on the wall clock.
type Result struct {
	At        time.Time
	Error     ErrorClass
	Output    any
	Artifacts map[string]any
}

type Attempt struct {
	At    time.Time
	Error ErrorClass
}

type Status string

const (
	Retrying  Status = "retrying"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
)

// Destination travels along one path. Only the incoming edge can authorize
// recovery of the carried failure, and only at its original Node.
type Destination struct {
	NodeID    string
	FailureID string
	Recovery  bool
}

type Run struct {
	ID string
	Destination
	Deadline time.Time
	Attempts []Attempt
	Status   Status
	RetryAt  time.Time
}

type FailedRun struct {
	NodeID      string
	Required    bool
	RecoveredBy string
}

// State contains one Graph Run's history and the Node Run being completed.
// Output and artifact values are immutable, as in workflow.NewValues.
type State struct {
	GraphRunID      string
	Input           any
	Successes       []workflow.Success
	Failures        map[string]FailedRun
	Run             Run
	CancelRequested bool
	ConditionFailed bool
}

// HasFailure is consulted after all running and pending work has drained.
func (s State) HasFailure() bool {
	if s.ConditionFailed {
		return true
	}
	for _, f := range s.Failures {
		if f.Required && f.RecoveredBy == "" {
			return true
		}
	}
	return false
}

type EventKind string

const (
	AttemptRecorded       EventKind = "attempt_recorded"
	RetryScheduled        EventKind = "retry_scheduled"
	NodeSucceeded         EventKind = "node_succeeded"
	NodeFailed            EventKind = "node_failed"
	FailureRecovered      EventKind = "failure_recovered"
	CancellationRequested EventKind = "cancellation_requested"
	ConditionFailed       EventKind = "condition_failed"
)

type Event struct {
	Kind      EventKind
	RunID     string
	Attempt   int
	Error     ErrorClass
	RetryAt   time.Time
	FailureID string
}

type Decision struct {
	State          State
	Events         []Event
	Next           []Destination
	ConditionError error
}
