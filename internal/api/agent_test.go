package api

import (
	"encoding/json"
	"testing"

	"github.com/version-1/amida/internal/workflow"
)

func TestAgentInChildGraph(t *testing.T) {
	fixed := &workflow.Snapshot{Workflow: json.RawMessage(`{
		"root":{"input":{},"output":{},"start":"step","nodes":[
			{"id":"step","action":{"type":"graph","workspace":"isolated","inline":{
				"input":{},"output":{},"start":"step","nodes":[
					{"id":"step","action":{"type":"agent","prompt":"review"},"output":{"type":"object"}}
				]
			}}}
		]}
	}`)}
	plan, err := prepareRun(fixed, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	call := plan.Graph.Nodes["step"]
	if !call.Isolated || call.Agent != nil || call.Child == nil || call.Child.Nodes["step"].Agent == nil || !hasAgent(plan.Graph) {
		t.Fatal("child agent lost its graph scope")
	}
}
