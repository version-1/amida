package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Bindings contains the JSON assignments from Node input or Graph publish.
type Bindings map[string]any
type SecretLookup func(name string) (string, bool)

// NodeInput returns transient values for execution only. Do not persist them.
func (v *Values) NodeInput(input Bindings, schema *Schema, lookup SecretLookup) (map[string]any, error) {
	return v.bind(input, schema, lookup, false)
}

func (v *Values) Publish(publish Bindings, schema *Schema) (map[string]any, error) {
	return v.bind(publish, schema, nil, true)
}

func (v *Values) bind(bindings Bindings, schema *Schema, lookup SecretLookup, publish bool) (map[string]any, error) {
	out := make(map[string]any, len(bindings))
	for _, name := range slices.Sorted(maps.Keys(bindings)) {
		if !identifier.MatchString(name) {
			return nil, ErrInvalid
		}
		value, err := v.assignment(bindings[name], lookup, publish)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = value
	}
	if err := schema.Validate(out); err != nil {
		return nil, err
	}
	return out, nil
}

func (v *Values) assignment(binding any, lookup SecretLookup, publish bool) (any, error) {
	if ref, ok := binding.(string); ok {
		return v.Resolve(ref)
	}
	obj, _ := binding.(map[string]any)
	if len(obj) != 1 {
		return nil, ErrInvalid
	}
	if literal, ok := obj["literal"]; ok {
		return literal, nil
	}
	if id, ok := obj["artifact_id"].(string); ok && strings.TrimSpace(id) != "" {
		return obj, nil
	}
	name, ok := obj["secret"].(string)
	if publish || !ok || !identifier.MatchString(name) {
		return nil, ErrInvalid
	}
	if lookup != nil {
		if secret, found := lookup(name); found {
			return secret, nil
		}
	}
	return nil, ErrUnavailable
}
