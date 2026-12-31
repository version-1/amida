package project

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/version-1/amida/internal/workflow"
)

func TestRunSnapshot(t *testing.T) {
	ctx := t.Context()
	s := service(t, t.TempDir())
	dir := t.TempDir()
	p, err := s.Create(ctx, dir)
	check(t, err)
	const main = "workflows/run.yaml"
	const shared = "graphs/check/graph.yaml"
	const child = `input: {}
output: {}
publish: {}
start: nested
nodes:
  - id: nested
    action:
      type: graph
      inline:
        input: {}
        output: {}
        publish: {}
        start: ask
        nodes:
          - id: ask
            action: {type: agent, prompt_file: ./ask.md}
            output: {$ref: ./schemas/result.json}
`
	files := map[string]string{
		main: `name: run
root:
  input: {}
  output: {}
  publish: {}
  start: current
  nodes:
    - id: current
      action: {type: graph, shared: {path: graphs/check/graph.yaml, version: latest}}
    - id: pinned
      action: {type: graph, shared: {path: graphs/check/graph.yaml, version: v1}}
  edges: [{from: current, to: current}]
`,
		shared:                                child,
		"graphs/check/ask.md":                 "original",
		"graphs/check/schemas/result.json":    `{"$ref":"value.json#/$defs/result"}`,
		"graphs/check/schemas/value.json":     `{"$defs":{"result":{"const":"old"}}}`,
		"graphs/check/v1/graph.yaml":          child,
		"graphs/check/v1/ask.md":              "pinned",
		"graphs/check/v1/schemas/result.json": `{"type":"object"}`,
	}
	for name, data := range files {
		_, err = s.SaveFile(ctx, p.ID, name, data, "")
		check(t, err)
	}
	first, err := s.Snapshot(ctx, p.ID, main)
	check(t, err)
	saved, err := json.Marshal(first)
	check(t, err)
	write := func(name, data string) {
		check(t, os.WriteFile(filepath.Join(dir, ".amida", name), []byte(data), 0600))
	}
	write(shared, strings.ReplaceAll(child, "nested", "changed"))
	write("graphs/check/ask.md", "updated")
	write("graphs/check/schemas/value.json", `{"$defs":{"result":{"const":"new"}}}`)
	second, err := s.Snapshot(ctx, p.ID, main)
	check(t, err)
	prompt := filepath.Join(dir, ".amida/graphs/check/ask.md")
	check(t, os.Remove(prompt))
	if snap, err := s.Snapshot(ctx, p.ID, main); err == nil || snap != nil {
		t.Fatal("started without prompt")
	}
	outside := filepath.Join(t.TempDir(), "other.md")
	check(t, os.WriteFile(outside, []byte("outside"), 0600))
	check(t, os.Symlink(outside, prompt))
	if snap, err := s.Snapshot(ctx, p.ID, main); err == nil || snap != nil {
		t.Fatal("followed symlink")
	}
	var resumed workflow.Snapshot
	check(t, json.Unmarshal(saved, &resumed))
	for _, snap := range []*workflow.Snapshot{first, &resumed, second} {
		pinned, err := snap.Graph(shared, "v1")
		check(t, err)
		if !strings.Contains(string(pinned), `"prompt":"pinned"`) {
			t.Fatal(string(pinned))
		}
		latest, err := snap.Graph(shared, "latest")
		check(t, err)
		wantID, wantPrompt, wantValue := "nested", "original", "old"
		if snap == second {
			wantID, wantPrompt, wantValue = "changed", "updated", "new"
		}
		var graph struct {
			Start string
			Nodes []struct {
				Action struct {
					Inline struct {
						Nodes []struct {
							Action struct{ Prompt string }
							Output any
						}
					}
				}
			}
		}
		check(t, json.Unmarshal(latest, &graph))
		ask := graph.Nodes[0].Action.Inline.Nodes[0]
		if graph.Start != wantID || ask.Action.Prompt != wantPrompt {
			t.Fatal(string(latest))
		}
		schema, err := workflow.CompileSchema(ask.Output)
		check(t, err)
		check(t, schema.Validate(wantValue))
		if schema.Validate("other") == nil {
			t.Fatal("schema lost")
		}
	}
}
