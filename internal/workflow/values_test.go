package workflow

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type object = map[string]any

func snapshot(t *testing.T, run string, input any, results ...Success) *Values {
	t.Helper()
	v, err := NewValues(run, input, nil, results)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestResolve(t *testing.T) {
	doc := object{"artifact_id": "doc-1"}
	docs := []any{doc, object{"artifact_id": "doc-2"}}
	input := object{"post": object{"title": "Hello"}, "empty": nil}
	v := snapshot(t, "parent", input,
		Success{"parent", "ask", object{"approved": false, "first": true}, object{"report": doc}},
		Success{"child", "ask", object{"approved": false}, nil},
		Success{"parent", "ask", object{"approved": true}, object{"report": docs}},
		Success{"child", "private", true, nil},
		Success{"parent", "winner", nil, nil})
	for _, tc := range []struct {
		name, ref string
		want      any
		err       error
	}{
		{"input", "${input}", input, nil},
		{"nested", "${input.post.title}", "Hello", nil},
		{"null", "${input.empty}", nil, nil},
		{"missing", "${input.missing}", nil, ErrUnavailable},
		{"null child", "${input.empty.name}", nil, ErrUnavailable},
		{"Any winner", "${nodes.winner.output}", nil, nil},
		{"Any pending", "${nodes.slow.output}", nil, ErrUnavailable},
		{"empty all", "${nodes.slow[all].output}", nil, ErrUnavailable},
		{"ambiguous", "${nodes.ask.output.approved}", nil, ErrAmbiguous},
		{"first", "${nodes.ask[1].output.approved}", false, nil},
		{"last", "${nodes.ask[latest].output.approved}", true, nil},
		{"all", "${nodes.ask[all].output.approved}", []any{false, true}, nil},
		{"one all", "${nodes.winner[all].output}", []any{nil}, nil},
		{"partial", "${nodes.ask[all].output.first}", nil, ErrUnavailable},
		{"range", "${nodes.ask[3].output}", nil, ErrUnavailable},
		{"overflow", "${nodes.ask[99999999999999999999999].output}", nil, ErrUnavailable},
		{"child private", "${nodes.private.output}", nil, ErrUnavailable},
		{"artifact", "${nodes.ask[1].artifacts.report.artifact_id}", "doc-1", nil},
		{"artifacts", "${nodes.ask[all].artifacts.report}", []any{doc, docs}, nil},
		{"missing artifact", "${nodes.ask[1].artifacts.other}", nil, ErrUnavailable},
		{"zero", "${nodes.ask[0].output}", nil, ErrInvalid},
		{"prefix", "text ${input}", nil, ErrInvalid},
		{"scope", "${parent.input}", nil, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := v.Resolve(tc.ref)
			if !errors.Is(err, tc.err) || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, %v; want %v, %v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestCondition(t *testing.T) {
	v := snapshot(t, "run", object{"nil": nil, "n": json.Number("9007199254740993"), "f": 1.5}, Success{"run", "ask", object{"approved": true}, nil})
	const answer = "${nodes.ask.output.approved}"
	for _, tc := range []struct {
		name string
		c    *Condition
		want bool
		err  error
	}{
		{"omitted", nil, true, nil},
		{"source", &Condition{answer, "eq", true}, true, nil},
		{"false condition", &Condition{answer, "ne", true}, false, nil},
		{"no coercion", &Condition{answer, "eq", "true"}, false, nil},
		{"null", &Condition{"${input.nil}", "eq", nil}, true, nil},
		{"numbers", &Condition{"${input.f}", "eq", json.Number("15e-1")}, true, nil},
		{"precision", &Condition{"${input.n}", "ne", json.Number("9007199254740992")}, true, nil},
		{"missing", &Condition{"${input.missing}", "ne", true}, false, ErrUnavailable},
		{"array", &Condition{"${nodes.ask[all].output.approved}", "ne", true}, false, ErrInvalid},
		{"object", &Condition{"${input}", "eq", nil}, false, ErrInvalid},
		{"operand", &Condition{answer, "ne", []any{}}, false, ErrInvalid},
		{"operator", &Condition{answer, "gt", true}, false, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := v.Evaluate(tc.c)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Fatalf("got %v, %v; want %v, %v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestPublicBoundary(t *testing.T) {
	parent := snapshot(t, "p", object{"private": true, "topic": "topic"})
	input, err := parent.NodeInput(Bindings{"text": "${input.topic}"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	child := snapshot(t, "c", input, Success{"p", "write", "private", nil}, Success{"c", "review", object{"ok": true, "internal": 1}, nil})
	output, err := child.Publish(Bindings{"ok": "${nodes.review.output.ok}", "title": "${input.text}"}, nil)
	if err != nil || !reflect.DeepEqual(output, object{"ok": true, "title": "topic"}) {
		t.Fatalf("%v %v", output, err)
	}
	for _, ref := range []string{"${input.private}", "${nodes.write.output}"} {
		if _, err := child.Resolve(ref); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: %v", ref, err)
		}
	}
	parent = snapshot(t, "p", nil, Success{"p", "child", output, nil})
	if _, err := parent.Resolve("${nodes.child.output.internal}"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestSchema(t *testing.T) {
	schema, err := CompileSchema(object{
		"type": "object", "required": []any{"topic"},
		"$defs":                 object{"text": object{"type": "string", "minLength": 1}},
		"properties":            object{"topic": object{"$ref": "#/$defs/text"}},
		"unevaluatedProperties": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	v := snapshot(t, "run", nil)
	for _, tc := range []struct {
		name  string
		input object
		want  error
	}{
		{"valid", object{"topic": "hello"}, nil},
		{"required", object{}, ErrInvalid},
		{"type", object{"topic": false}, ErrInvalid},
		{"length", object{"topic": ""}, ErrInvalid},
		{"extra", object{"topic": "hello", "other": nil}, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bindings := Bindings{}
			for k, x := range tc.input {
				bindings[k] = object{"literal": x}
			}
			_, graphErr := NewValues("run", tc.input, schema, nil)
			_, nodeErr := v.NodeInput(bindings, schema, nil)
			_, publishErr := v.Publish(bindings, schema)
			for _, err := range []error{graphErr, nodeErr, publishErr, schema.Validate(tc.input)} {
				if !errors.Is(err, tc.want) {
					t.Errorf("got %v, want %v", err, tc.want)
				}
			}
		})
	}
	for _, doc := range []any{object{"type": "typo"}, object{"$ref": "file:///missing.json"}} {
		if _, err := CompileSchema(doc); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
}

func TestBindings(t *testing.T) {
	v := snapshot(t, "run", nil)
	secret := object{"secret": "TOKEN"}
	lookup := func(name string) (string, bool) { return "sensitive", name == "TOKEN" }
	doc := object{"artifact_id": "doc-1"}
	got, err := v.NodeInput(Bindings{"doc": doc, "x": object{"literal": "${input}"}, "token": secret}, nil, lookup)
	if err != nil || !reflect.DeepEqual(got, object{"doc": doc, "x": "${input}", "token": "sensitive"}) {
		t.Fatal("unexpected Node input")
	}
	if _, err := v.NodeInput(Bindings{"token": secret}, nil, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	for _, bad := range []any{secret, object{"literal": nil, "secret": "TOKEN"}, object{"artifact_id": ""}, "text"} {
		if _, err := v.Publish(Bindings{"x": bad}, nil); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
	schema, err := CompileSchema(false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.NodeInput(Bindings{"token": secret}, schema, lookup); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("expected sanitized error")
	}
}
