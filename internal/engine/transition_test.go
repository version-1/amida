package engine

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/version-1/amida/internal/workflow"
)

func TestPolicies(t *testing.T) {
	edges := []Edge{{To: "implicit"}, {To: "success", Trigger: Success}, {To: "failure", Trigger: Failure}, {To: "always", Trigger: Always}}
	for _, tc := range []struct {
		name   string
		policy FailurePolicy
		class  ErrorClass
		want   []string
		cancel bool
	}{
		{"default", "", Execution, []string{"failure", "always"}, false},
		{"stop", StopBranch, Execution, []string{"failure", "always"}, false},
		{"continue", Continue, Execution, []string{"implicit", "failure", "always"}, false},
		{"fast", FailFast, Execution, nil, true},
		{"success", FailFast, "", []string{"implicit", "success", "always"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, required := range []*bool{nil, new(true), new(false)} {
				d := Decide(Node{OnFailure: tc.policy, Required: required, Edges: edges}, initial(), Result{Error: tc.class})
				var got []string
				for _, dest := range d.Next {
					got = append(got, dest.NodeID)
				}
				wantFailure := tc.class != "" && (required == nil || *required)
				if !slices.Equal(got, tc.want) || d.State.CancelRequested != tc.cancel || d.State.HasFailure() != wantFailure || (len(d.State.Failures) > 0) != (tc.class != "") {
					t.Fatalf("required=%v: %+v", required, d)
				}
			}
		})
	}
}

func TestValidationBeforeRetryAndEdges(t *testing.T) {
	schema, err := workflow.CompileSchema(map[string]any{"type": "boolean"})
	if err != nil {
		t.Fatal(err)
	}
	node := Node{Output: schema, Retry: RetryPolicy{MaxAttempts: 2, Errors: []ErrorClass{Validation}},
		Edges: []Edge{
			{To: "fix", Trigger: Failure, Condition: missing()},
			{To: "yes", Condition: &workflow.Condition{Ref: "${nodes.test.output}", Op: "eq", Value: true}},
			{To: "no", Condition: &workflow.Condition{Ref: "${nodes.test.output}", Op: "eq", Value: false}},
		}}
	at := time.Unix(1, 0)
	first := Decide(node, initial(), Result{At: at, Output: "false", Artifacts: map[string]any{"bad": "x"}})
	if first.State.Run.Status != Retrying || first.State.Run.Attempts[0].Error != Validation || !first.State.Run.RetryAt.Equal(at) || len(first.State.Successes) != 0 || first.ConditionError != nil || len(first.Next) != 0 {
		t.Fatalf("%+v", first)
	}
	second := Decide(node, first.State, Result{At: at, Output: false})
	if second.State.Run.Status != Succeeded || len(second.State.Run.Attempts) != 2 || !second.State.Run.RetryAt.IsZero() || len(second.State.Successes) != 1 || !slices.Equal(second.Next, []Destination{{NodeID: "no"}}) {
		t.Fatalf("%+v", second)
	}
	node.Retry.Errors = nil
	node.Edges = nil
	invalid := Decide(node, initial(), Result{Output: 42})
	if invalid.State.Run.Status != Failed || invalid.State.Run.Attempts[0].Error != Validation {
		t.Fatalf("%+v", invalid)
	}
}

func TestConditionErrorStopsAllEdges(t *testing.T) {
	node := Node{Edges: []Edge{{To: "first"}, {To: "second", Condition: missing()}}}
	d := Decide(node, initial(), Result{})
	if !errors.Is(d.ConditionError, workflow.ErrUnavailable) || len(d.Next) != 0 || !d.State.HasFailure() || d.State.Run.Status != Succeeded || len(d.State.Successes) != 1 || d.Events[2].Kind != ConditionFailed {
		t.Fatalf("%+v", d)
	}
}

func TestRecovery(t *testing.T) {
	for _, tc := range []struct {
		name      string
		recovery  bool
		target    string
		class     ErrorClass
		recovered bool
	}{
		{"retest", true, "test", "", true},
		{"ordinary loop", false, "test", "", false},
		{"wrong node", true, "other", "", false},
		{"failed retest", true, "test", Execution, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := initial()
			s.Failures = map[string]FailedRun{"earlier": {NodeID: "test", Required: true}}
			failed := Decide(Node{Edges: []Edge{{To: "fix", Trigger: Failure}}}, s, Result{Error: Execution})
			if len(s.Failures) != 1 || len(failed.Next) != 1 || failed.Next[0].FailureID != "r" {
				t.Fatalf("%+v", failed)
			}
			fix := failed.State
			fix.Run = Run{ID: "fix1", Destination: failed.Next[0]}
			fixed := Decide(Node{Edges: []Edge{{To: tc.target, Recovery: tc.recovery}}}, fix, Result{})
			if len(fixed.Next) != 1 || fixed.State.Failures["r"].RecoveredBy != "" || fixed.Next[0].FailureID != "r" {
				t.Fatalf("%+v", fixed)
			}
			retest := fixed.State
			retest.Run = Run{ID: "again", Destination: fixed.Next[0]}
			done := Decide(Node{}, retest, Result{Error: tc.class})
			if earlier, ok := done.State.Failures["earlier"]; !ok || earlier != s.Failures["earlier"] {
				t.Fatalf("previous failure changed or disappeared: %+v", done.State.Failures)
			}
			if (done.State.Failures["r"].RecoveredBy == "again") != tc.recovered || !done.State.HasFailure() || retest.Failures["r"].RecoveredBy != "" {
				t.Fatalf("%+v", done)
			}
			if tc.recovered {
				if len(done.Events) != 3 || done.Events[2].FailureID != "r" || done.Events[2].Kind != FailureRecovered {
					t.Fatalf("%+v", done.Events)
				}
				delete(done.State.Failures, "earlier")
				if done.State.HasFailure() {
					t.Fatal("recovered required failure counted")
				}
			}
		})
	}
}

func TestRetryDoesNotEvaluateEdges(t *testing.T) {
	node := Node{Retry: RetryPolicy{MaxAttempts: 2}, Edges: []Edge{{To: "always", Trigger: Always, Condition: missing()}, {To: "fix", Trigger: Failure}}}
	d := Decide(node, initial(), Result{Error: Timeout})
	if d.State.Run.Status != Retrying || d.ConditionError != nil || len(d.Next) != 0 || d.State.HasFailure() {
		t.Fatalf("%+v", d)
	}
}
