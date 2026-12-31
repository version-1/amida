package workflow

import (
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"
)

const simpleGraph = `{input: {}, output: {}, publish: {}, start: a, nodes: [{id: a, action: {type: human, prompt: ask}}]}`
const mainDoc = "name: main\nroot: " + simpleGraph
const sharedAction = "{type: graph, shared: {path: graphs/g.yaml, version: latest}}"

func lookup(files map[string]string) func(string) (string, error) {
	return func(name string) (string, error) {
		data, ok := files[name]
		if !ok {
			return "", fs.ErrNotExist
		}
		return data, nil
	}
}

func TestFreezeExamples(t *testing.T) {
	for _, name := range []string{"review.yaml", "loop.json"} {
		data, err := os.ReadFile("../../schemas/test/" + name)
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]string{
			"workflows/" + name:            string(data),
			"graphs/archive/v1/graph.yaml": simpleGraph,
			"graphs/audit.json":            `{"input":{},"output":{},"publish":{},"start":"a","nodes":[{"id":"a","action":{"type":"human","prompt":"ask"}}]}`,
		}
		snapshot, err := Freeze("workflows/"+name, lookup(files))
		if err != nil {
			t.Fatal(name, err)
		}
		if !json.Valid(snapshot.Workflow) {
			t.Fatal("invalid workflow")
		}
	}
}

func TestSchemaBundlePreservesDefinitions(t *testing.T) {
	const name = "workflows/main.yaml"
	doc := strings.Replace(mainDoc, "output: {}", `output: {
  $defs: {amida0: {type: string}},
  allOf: [{$ref: '#/$defs/amida0'}, {$ref: x.schema.json}, {$ref: x.schema.json}],
  examples: [{$ref: not-a-file}]
}`, 1)
	files := map[string]string{
		name:                      doc,
		"workflows/x.schema.json": `{"$defs":{"value":{"const":"ok"}},"$ref":"#/$defs/value"}`,
	}
	reads := 0
	snap, err := Freeze(name, func(path string) (string, error) {
		reads++
		return lookup(files)(path)
	})
	if err != nil {
		t.Fatal(err)
	}
	if reads != 2 {
		t.Fatalf("read %d files", reads)
	}
	var decoded struct{ Root struct{ Output any } }
	if err := json.Unmarshal(snap.Workflow, &decoded); err != nil {
		t.Fatal(err)
	}
	schema, err := CompileSchema(decoded.Root.Output)
	if err != nil {
		t.Fatal(err)
	}
	if schema.Validate("ok") != nil || schema.Validate("other") == nil {
		t.Fatal(string(snap.Workflow))
	}
}

func TestFreezeRejectsInvalid(t *testing.T) {
	replace := func(old, new string) string { return strings.Replace(mainDoc, old, new, 1) }
	for name, doc := range map[string]string{
		"unknown action":     replace("human", "script"),
		"unknown start":      replace("start: a", "start: b"),
		"duplicate id":       replace("}]", "}, {id: a, action: {type: human, prompt: again}}]"),
		"duplicate key":      replace("start: a", "start: a, start: b"),
		"multiple documents": mainDoc + "\n---\n{}",
		"nonstring key":      replace("publish: {}", "publish: {1: 2}"),
		"unknown result":     replace("publish: {}", "publish: {x: '${nodes.b.output}'}"),
		"unknown edge":       replace("start: a", "start: a, edges: [{from: a, to: b}]"),
		"unknown fork":       replace("id: a", "id: a, join: {fork: b}"),
		"missing fixed":      replace("{type: human, prompt: ask}", strings.Replace(sharedAction, "latest", "v1", 1)),
		"missing version":    replace("{type: human, prompt: ask}", strings.Replace(sharedAction, ", version: latest", "", 1)),
		"cycle":              replace("{type: human, prompt: ask}", sharedAction),
		"outside":            replace("output: {}", "output: {$ref: ../../out.schema.json}"),
		"bad schema":         replace("output: {}", "output: {$ref: bad.schema.json}"),
		"schema cycle":       replace("output: {}", "output: {$ref: loop.schema.json}"),
		"missing prompt":     replace("action: {type: human, prompt: ask}", "output: {}, action: {type: agent, prompt_file: missing.md}"),
		"bad inline":         replace("{type: human, prompt: ask}", "{type: graph, inline: "+strings.Replace(simpleGraph, "start: a", "start: b", 1)+"}"),
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"workflows/main.yaml": doc,
				"graphs/g.yaml":              strings.Replace(simpleGraph, "{type: human, prompt: ask}", sharedAction, 1),
				"workflows/bad.schema.json":  `{"type":"wrong"}`,
				"workflows/loop.schema.json": `{"$ref":"loop.schema.json"}`}
			if name == "missing fixed" {
				files["graphs/g.yaml"] = simpleGraph
			}
			if snap, err := Freeze("workflows/main.yaml", lookup(files)); err == nil || snap != nil {
				t.Fatalf("accepted %s", doc)
			}
		})
	}
}
