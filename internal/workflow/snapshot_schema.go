package workflow

import (
	"fmt"
	"maps"
	"strings"
)

func (f *freezer) schemas(source string, owner jsonObject, keys ...string) error {
	for _, key := range keys {
		schema, ok := owner[key]
		if !ok {
			continue
		}
		b := bundle{freezer: f, refs: map[string]string{}}
		if root, ok := schema.(jsonObject); ok {
			existing, _ := root["$defs"].(jsonObject)
			b.defs = maps.Clone(existing)
			if b.defs == nil {
				b.defs = jsonObject{}
			}
			if err := b.visit(source, "", root); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			if len(b.refs) > 0 {
				root["$defs"] = b.defs
			}
		}
		if _, err := CompileSchema(schema); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	return nil
}

// Keep each external resource once and rebase its JSON pointers into the
// containing schema. No network or filesystem loader is needed at execution.
type bundle struct {
	*freezer
	refs map[string]string
	defs jsonObject
}

func (b *bundle) resolve(source, prefix, ref string) (string, error) {
	file, fragment, _ := strings.Cut(ref, "#")
	if fragment != "" && !strings.HasPrefix(fragment, "/") {
		return "", fmt.Errorf("%w: expected JSON pointer", ErrInvalid)
	}
	if file == "" {
		return "#" + prefix + fragment, nil
	}
	name := relative(source, file)
	if b.active[name] || len(b.active) >= 128 {
		return "", fmt.Errorf("%w: cyclic or too deep schema reference %s", ErrInvalid, name)
	}
	if pointer, ok := b.refs[name]; ok {
		return pointer + fragment, nil
	}
	data, err := b.load(name, "schema")
	if err != nil {
		return "", err
	}
	doc, err := document(name, data)
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("amida%d", len(b.refs))
	for b.defs[key] != nil {
		key += "_"
	}
	pointer := "/$defs/" + key
	b.refs[name] = "#" + pointer
	b.defs[key] = doc
	b.active[name] = true
	defer delete(b.active, name)
	if err = b.visit(name, pointer, doc); err != nil {
		return "", err
	}
	return "#" + pointer + fragment, nil
}

// Walk only schema-valued keywords. Examples, enum and const are literal data.
func (b *bundle) visit(source, prefix string, value any) error {
	s, ok := value.(jsonObject)
	if !ok {
		return nil
	}
	if ref, ok := s["$ref"].(string); ok {
		resolved, err := b.resolve(source, prefix, ref)
		if err != nil {
			return err
		}
		s["$ref"] = resolved
	}
	for key, v := range s {
		switch key {
		case "$defs", "definitions", "properties", "patternProperties", "dependentSchemas":
			children, _ := v.(jsonObject)
			for _, child := range children {
				if err := b.visit(source, prefix, child); err != nil {
					return err
				}
			}
		case "allOf", "anyOf", "oneOf", "prefixItems":
			children, _ := v.([]any)
			for _, child := range children {
				if err := b.visit(source, prefix, child); err != nil {
					return err
				}
			}
		case "items", "contains", "additionalProperties", "propertyNames", "unevaluatedProperties", "unevaluatedItems", "not", "if", "then", "else", "contentSchema":
			if err := b.visit(source, prefix, v); err != nil {
				return err
			}
		}
	}
	return nil
}
