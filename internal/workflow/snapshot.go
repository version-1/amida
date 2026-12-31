package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// Snapshot is self-contained. Persist it as JSON and use Graph for every
// shared action, including after resume. Prompts and schemas are embedded.
type Snapshot struct {
	Source   string                     `json:"source"`
	Workflow json.RawMessage            `json:"workflow"`
	Shared   map[string]json.RawMessage `json:"shared"`
}

// Fixed versions live beside the current definition in a version directory.
// Their prompts and schemas are relative to that directory as well.
func graphPath(name, version string) string {
	if version == "latest" {
		return path.Clean(name)
	}
	return path.Join(path.Dir(name), version, path.Base(name))
}

func (s Snapshot) Graph(name, version string) (json.RawMessage, error) {
	data, ok := s.Shared[graphPath(name, version)]
	if !ok {
		return nil, ErrUnavailable
	}
	return data, nil
}

type freezer struct {
	read     func(string) (string, error)
	files    map[string]string
	active   map[string]bool
	snapshot Snapshot
	contract *Schema
}

func Freeze(name string, read func(string) (string, error)) (*Snapshot, error) {
	contract, err := definitionSchema()
	if err != nil {
		return nil, err
	}
	f := freezer{read: read, files: map[string]string{}, active: map[string]bool{}, contract: contract,
		snapshot: Snapshot{Source: name, Shared: map[string]json.RawMessage{}}}
	data, err := f.load(name, "workflow")
	if err != nil {
		return nil, err
	}
	doc, err := document(name, data)
	if err != nil {
		return nil, err
	}
	if err = contract.Validate(doc); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err = f.graph(name, doc.(jsonObject)["root"].(jsonObject)); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	f.snapshot.Workflow, err = json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return &f.snapshot, nil
}

func (f *freezer) load(name, kind string) (string, error) {
	if FileKind(name) != kind {
		return "", fmt.Errorf("%w: expected %s path %q", ErrInvalid, kind, name)
	}
	if data, ok := f.files[name]; ok {
		return data, nil
	}
	data, err := f.read(name)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	f.files[name] = data
	return data, nil
}

func (f *freezer) shared(ref jsonObject) error {
	name := graphPath(ref["path"].(string), ref["version"].(string))
	if f.snapshot.Shared[name] != nil {
		return nil
	}
	if f.active[name] || len(f.active) >= 128 {
		return fmt.Errorf("%w: cyclic or too deep graph reference %s", ErrInvalid, name)
	}
	f.active[name] = true
	defer delete(f.active, name)
	data, err := f.load(name, "graph")
	if err != nil {
		return err
	}
	doc, err := document(name, data)
	if err != nil {
		return err
	}
	if err = f.contract.Validate(jsonObject{"name": name, "root": doc}); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if err = f.graph(name, doc.(jsonObject)); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	f.snapshot.Shared[name], err = json.Marshal(doc)
	return err
}

func relative(source, ref string) string {
	if path.IsAbs(ref) {
		return ""
	}
	return path.Join(path.Dir(source), ref)
}

// Only definition references recurse. Edges are checked by ID, never traversed.
func (f *freezer) graph(source string, g jsonObject) error {
	if err := checkIDs(g); err != nil {
		return err
	}
	if err := f.schemas(source, g, "input", "output"); err != nil {
		return err
	}
	for _, raw := range g["nodes"].([]any) {
		n := raw.(jsonObject)
		if err := f.schemas(source, n, "input_schema", "output"); err != nil {
			return err
		}
		a := n["action"].(jsonObject)
		if prompt, ok := a["prompt_file"].(string); ok {
			text, err := f.load(relative(source, prompt), "markdown")
			if err != nil {
				return err
			}
			if strings.TrimSpace(text) == "" {
				return fmt.Errorf("%w: empty prompt", ErrInvalid)
			}
			a["prompt"] = text
			delete(a, "prompt_file")
		}
		if inline, ok := a["inline"].(jsonObject); ok {
			if err := f.graph(source, inline); err != nil {
				return err
			}
		}
		if shared, ok := a["shared"].(jsonObject); ok {
			if err := f.shared(shared); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkIDs(g jsonObject) error {
	ids := map[string]bool{}
	nodes := g["nodes"].([]any)
	for _, raw := range nodes {
		key := raw.(jsonObject)["id"].(string)
		if ids[key] {
			return fmt.Errorf("%w: duplicate node %s", ErrInvalid, key)
		}
		ids[key] = true
	}
	check := func(value any) error {
		ref, ok := value.(string)
		if !ok {
			return nil
		}
		match := reference.FindStringSubmatch(ref)
		if match == nil || match[1] != "" && !ids[match[1]] {
			return fmt.Errorf("%w: unknown result %s", ErrInvalid, ref)
		}
		return nil
	}
	if !ids[g["start"].(string)] {
		return fmt.Errorf("%w: unknown start %s", ErrInvalid, g["start"])
	}
	for _, value := range g["publish"].(jsonObject) {
		if err := check(value); err != nil {
			return err
		}
	}
	for _, raw := range nodes {
		n := raw.(jsonObject)
		if join, ok := n["join"].(jsonObject); ok && !ids[join["fork"].(string)] {
			return fmt.Errorf("%w: unknown fork", ErrInvalid)
		}
		inputs, _ := n["input"].(jsonObject)
		for _, value := range inputs {
			if err := check(value); err != nil {
				return err
			}
		}
	}
	edges, _ := g["edges"].([]any)
	for _, raw := range edges {
		e := raw.(jsonObject)
		if !ids[e["from"].(string)] || !ids[e["to"].(string)] {
			return fmt.Errorf("%w: unknown edge endpoint", ErrInvalid)
		}
		if c, ok := e["condition"].(jsonObject); ok {
			if err := check(c["ref"]); err != nil {
				return err
			}
		}
	}
	return nil
}
