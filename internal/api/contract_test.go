package api

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func fixture(t *testing.T, name string, dst any) {
	t.Helper()
	data, err := os.ReadFile("../../api/fixtures/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatal(err)
	}
}

func TestContract(t *testing.T) {
	spec, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Validate(t.Context()); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, path, media string
		model             any
	}{
		{"run", "/api/v1/runs/{id}", "application/json", &Run{}},
		{"event", "/api/v1/runs/{id}/events", "text/event-stream", &RunEvent{}},
	} {
		schema := spec.Paths.Value(tc.path).Get.Responses.Status(200).Value.Content.Get(tc.media).Schema.Value
		var value any
		fixture(t, tc.name, &value)
		if err := schema.VisitJSON(value); err != nil {
			t.Fatal(err)
		}
		fixture(t, tc.name, tc.model)
		encoded, err := json.Marshal(tc.model)
		if err != nil {
			t.Fatal(err)
		}
		var decoded any
		if err := json.Unmarshal(encoded, &decoded); err != nil || !reflect.DeepEqual(value, decoded) {
			t.Fatalf("%s round trip: %s (%v)", tc.name, encoded, err)
		}
		if tc.name == "event" {
			var invalid []any
			fixture(t, "invalid-events", &invalid)
			for i, event := range invalid {
				if schema.VisitJSON(event) == nil {
					t.Errorf("accepted invalid event %d", i)
				}
			}
		}
	}
}
