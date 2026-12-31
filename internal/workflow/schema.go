package workflow

import (
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Schema is compiled once from a definition. Nil denotes an omitted optional
// Node schema. Explicit JSON false is a schema that rejects all values.
type Schema struct{ compiled *jsonschema.Schema }

func CompileSchema(document any) (*Schema, error) {
	const url = "https://amida.invalid/schema.json"
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	// External resources must be resolved at definition load time.
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	if err := compiler.AddResource(url, document); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	compiled, err := compiler.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return &Schema{compiled}, nil
}

// Validate checks a JSON value, including a Node attempt's output before commit.
func (s *Schema) Validate(value any) error {
	if s == nil {
		return nil
	}
	if s.compiled == nil || s.compiled.Validate(value) != nil {
		// Validator diagnostics can include secret values.
		return fmt.Errorf("%w: JSON Schema validation failed", ErrInvalid)
	}
	return nil
}

// AllowsObjectRoot checks explicit type constraints along a resolved $ref
// chain. Full validation still runs against the actual output.
func (s *Schema) AllowsObjectRoot() bool {
	var object jsonschema.Types
	object.Add("object")
	seen := map[*jsonschema.Schema]bool{}
	for root := s.compiled; root != nil; root = root.Ref {
		if seen[root] || root.Bool != nil && !*root.Bool || root.Types != nil && *root.Types != object {
			return false
		}
		seen[root] = true
	}
	return true
}
