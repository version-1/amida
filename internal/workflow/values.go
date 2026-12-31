// Package workflow evaluates JSON values in a single Graph Run.
package workflow

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	ErrUnavailable = errors.New("unavailable")
	ErrAmbiguous   = errors.New("ambiguous")
	ErrInvalid     = errors.New("invalid workflow value")
)

const id = "[A-Za-z_][A-Za-z0-9_-]*"

var (
	identifier = regexp.MustCompile("^" + id + "$")
	reference  = regexp.MustCompile(`^\$\{(?:input|nodes\.(` + id + `)(?:\[(latest|all|[1-9][0-9]*)\])?\.(?:output|artifacts\.(` + id + `)))((?:\.` + id + `)*)\}$`)
)

// Success is one committed successful Node Run, never an intermediate attempt.
// A child Graph contributes only its published output and exported artifacts.
type Success struct {
	GraphRunID string
	NodeID     string
	Output     any
	Artifacts  map[string]any
}

type Values struct {
	input   any
	results map[string][]Success
}

// NewValues reads successes in persisted completion order, including the source
// of the current edge. Supply immutable JSON data up to the evaluation point.
func NewValues(runID string, input any, schema *Schema, successes []Success) (*Values, error) {
	if runID == "" {
		return nil, fmt.Errorf("%w: empty Graph Run ID", ErrInvalid)
	}
	if err := schema.Validate(input); err != nil {
		return nil, fmt.Errorf("graph input: %w", err)
	}
	v := &Values{input: input, results: make(map[string][]Success)}
	for _, s := range successes {
		if s.GraphRunID == runID {
			v.results[s.NodeID] = append(v.results[s.NodeID], s)
		}
	}
	return v, nil
}

// Resolve never waits for another branch or schedules work.
func (v *Values) Resolve(ref string) (any, error) {
	match := reference.FindStringSubmatch(ref)
	if match == nil {
		return nil, fmt.Errorf("%w: reference syntax", ErrInvalid)
	}
	node, selector, artifact, path := match[1], match[2], match[3], match[4]
	if node == "" {
		return field(v.input, path)
	}
	results, err := selectResults(v.results[node], selector)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ref, err)
	}
	values := make([]any, 0, len(results))
	for _, result := range results {
		value := result.Output
		if artifact != "" {
			var ok bool
			value, ok = result.Artifacts[artifact]
			if !ok {
				return nil, fmt.Errorf("%s: %w", ref, ErrUnavailable)
			}
		}
		value, err = field(value, path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref, err)
		}
		values = append(values, value)
	}
	if selector == "all" {
		return values, nil
	}
	return values[0], nil
}

func selectResults(results []Success, selector string) ([]Success, error) {
	n := len(results)
	if n == 0 {
		return nil, ErrUnavailable
	}
	switch selector {
	case "":
		if n > 1 {
			return nil, ErrAmbiguous
		}
		return results, nil
	case "all":
		return results, nil
	case "latest":
		return results[n-1:], nil
	default:
		index, err := strconv.Atoi(selector)
		if err != nil || index < 1 || index > n {
			return nil, ErrUnavailable
		}
		return results[index-1 : index], nil
	}
}

func field(value any, path string) (any, error) {
	if path == "" {
		return value, nil
	}
	for key := range strings.SplitSeq(path[1:], ".") {
		obj, _ := value.(map[string]any)
		var ok bool
		value, ok = obj[key]
		if !ok {
			return nil, fmt.Errorf("%w: field %s", ErrUnavailable, key)
		}
	}
	return value, nil
}
