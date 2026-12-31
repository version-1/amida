package engine

import (
	"testing"
	"time"

	"github.com/version-1/amida/internal/workflow"
)

func initial() State {
	return State{GraphRunID: "g", Run: Run{ID: "r", Destination: Destination{NodeID: "test"}}}
}

func TestRetryClasses(t *testing.T) {
	for _, tc := range []struct {
		class    ErrorClass
		standard bool
	}{
		{Timeout, true}, {Transient, true}, {RateLimit, true}, {Validation, false},
		{Permission, false}, {Execution, false}, {WaitTimeout, false}, {Unknown, false},
	} {
		t.Run(string(tc.class), func(t *testing.T) {
			for _, policy := range []struct {
				name  string
				retry RetryPolicy
				want  bool
			}{
				{"omitted", RetryPolicy{}, false},
				{"standard", RetryPolicy{MaxAttempts: 2}, tc.standard},
				{"explicit", RetryPolicy{MaxAttempts: 2, Errors: []ErrorClass{tc.class}}, true},
				{"replacement", RetryPolicy{MaxAttempts: 2, Errors: []ErrorClass{Execution}}, tc.class == Execution},
			} {
				t.Run(policy.name, func(t *testing.T) {
					got := Decide(Node{Retry: policy.retry}, initial(), Result{Error: tc.class})
					if (got.State.Run.Status == Retrying) != policy.want || got.State.Run.Attempts[0].Error != tc.class || (len(got.State.Failures) == 0) != policy.want {
						t.Fatalf("%+v", got)
					}
				})
			}
		})
	}
}

func TestRetryLimitAndDeadline(t *testing.T) {
	node := Node{Retry: RetryPolicy{MaxAttempts: 3, IntervalMS: 500, Multiplier: 2}, OnFailure: FailFast,
		Edges: []Edge{{To: "bad", Trigger: Always, Condition: missing()}}}
	start := time.Unix(100, 0)
	for _, tc := range []struct {
		name   string
		prior  int
		budget time.Duration
		wait   time.Duration
	}{
		{"first", 0, 2 * time.Second, 500 * time.Millisecond},
		{"second", 1, 2 * time.Second, time.Second},
		{"exhausted", 2, 5 * time.Second, 0},
		{"deadline", 1, time.Second, 0},
		{"expired", 0, -time.Second, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := initial()
			s.Run.Deadline = start.Add(tc.budget)
			s.Run.Attempts = make([]Attempt, tc.prior)
			d := Decide(node, s, Result{Error: Transient, At: start})
			run := d.State.Run
			if len(run.Attempts) != tc.prior+1 || run.ID != "r" || len(d.Next) != 0 || d.ConditionError != nil {
				t.Fatalf("%+v", d)
			}
			if tc.wait > 0 {
				if run.Status != Retrying || !run.RetryAt.Equal(start.Add(tc.wait)) || d.State.CancelRequested || len(d.State.Failures) != 0 || len(d.Events) != 2 || d.Events[1].Kind != RetryScheduled {
					t.Fatalf("%+v", d)
				}
			} else if run.Status != Failed || !run.RetryAt.IsZero() || !d.State.CancelRequested || len(d.State.Failures) != 1 {
				t.Fatalf("%+v", d)
			}
		})
	}
}

func missing() *workflow.Condition {
	return &workflow.Condition{Ref: "${nodes.absent.output}", Op: "eq", Value: true}
}
