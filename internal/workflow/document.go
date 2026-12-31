package workflow

import (
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"

	"github.com/version-1/amida/schemas"
	"gopkg.in/yaml.v3"
)

type jsonObject = map[string]any

var definitionSchema = sync.OnceValues(func() (*Schema, error) {
	var doc jsonObject
	if err := json.Unmarshal([]byte(schemas.Workflow), &doc); err != nil {
		return nil, err
	}
	return CompileSchema(doc)
})

func document(name, data string) (any, error) {
	var doc yaml.Node
	decoder := yaml.NewDecoder(strings.NewReader(data))
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) != 1 || decoder.Decode(new(yaml.Node)) != io.EOF {
		return nil, fmt.Errorf("%w: expected one document in %s", ErrInvalid, name)
	}
	if err := checkYAML(doc.Content[0], 0); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	var value any
	if path.Ext(name) == ".json" {
		d := json.NewDecoder(strings.NewReader(data))
		d.UseNumber()
		if !json.Valid([]byte(data)) || d.Decode(&value) != nil {
			return nil, fmt.Errorf("%w: invalid JSON in %s", ErrInvalid, name)
		}
	} else if err := doc.Decode(&value); err != nil {
		return nil, fmt.Errorf("%w: invalid YAML in %s", ErrInvalid, name)
	} else if _, err := json.Marshal(value); err != nil {
		return nil, fmt.Errorf("%w: non-JSON value in %s", ErrInvalid, name)
	}
	return value, nil
}

// Inspect keys before decoding into a map, which would overwrite duplicates.
func checkYAML(n *yaml.Node, depth int) error {
	if depth > 128 {
		return fmt.Errorf("%w: document nesting", ErrInvalid)
	}
	switch n.Kind {
	case yaml.MappingNode:
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.ShortTag() != "!!str" || seen[k.Value] {
				return fmt.Errorf("%w: invalid or duplicate key at line %d", ErrInvalid, k.Line)
			}
			seen[k.Value] = true
		}
	case yaml.SequenceNode:
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!str", "!!null", "!!int", "!!bool", "!!float":
		default:
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	for _, child := range n.Content {
		if err := checkYAML(child, depth+1); err != nil {
			return err
		}
	}
	return nil
}
