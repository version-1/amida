// Package action runs one local Node attempt. Retry and persistence belong to
// the caller. Only Result may be recorded, never the resolved request.
package action

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/version-1/amida/internal/workflow"
)

type Definition struct {
	Type    string   `json:"type"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	Method  string   `json:"method,omitempty"`
	URL     string   `json:"url,omitempty"`
}

func (d Definition) Validate() error {
	switch d.Type {
	case "command":
		if strings.TrimSpace(d.Command) == "" || strings.ContainsRune(d.Command, 0) || d.Method != "" || d.URL != "" {
			return workflow.ErrInvalid
		}
		for _, arg := range d.Args {
			if strings.ContainsRune(arg, 0) {
				return workflow.ErrInvalid
			}
		}
	case "http":
		switch d.Method {
		case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD":
		default:
			return workflow.ErrInvalid
		}
		u, err := url.Parse(d.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
			strings.ContainsAny(d.URL, " \t\r\n") || d.Command != "" || d.Args != nil {
			return workflow.ErrInvalid
		}
	default:
		return workflow.ErrInvalid
	}
	return nil
}

type Attempt struct {
	ID                        string
	Workspace                 string
	Action                    Definition
	Values                    *workflow.Values
	Input                     workflow.Bindings
	InputSchema, OutputSchema *workflow.Schema
}

type Failure string

const (
	Validation Failure = "validation"
	Permission Failure = "permission"
	Execution  Failure = "execution"
	Timeout    Failure = "timeout"
	Transient  Failure = "transient"
	RateLimit  Failure = "rate_limit"
)

// Cancellation ends an attempt without a retryable failure. A successful
// JSON null is distinguished by the absence of both Canceled and Failure.
type Result struct {
	AttemptID string
	Output    any
	Failure   Failure
	Canceled  bool
}

type Executor struct {
	Lookup    workflow.SecretLookup
	Transport http.RoundTripper // nil uses http.DefaultTransport
}

// Run sends JSON on stdin or, for nonempty HTTP input, in the request
// body. Outputs must be a single JSON value. HEAD, 204 and 205 yield null.
// Cancellation stops the direct child process, not its descendants.
func (e Executor) Run(ctx context.Context, a Attempt) Result {
	r := Result{AttemptID: a.ID}
	if a.ID == "" || a.Values == nil || a.Action.Validate() != nil || (a.Action.Type == "command" && a.Workspace == "") {
		r.Failure = Validation
		return r
	}
	if r.interrupted(ctx) {
		return r
	}

	input, secrets, failure := e.resolve(ctx, a)
	r.Failure = failure
	if r.interrupted(ctx) || failure != "" {
		return r
	}
	body, err := json.Marshal(input)
	if err != nil {
		r.Failure = Validation
		return r
	}

	var data []byte
	switch a.Action.Type {
	case "command":
		data, r.Failure = command(ctx, a.Action, a.Workspace, body)
	case "http":
		data, r.Failure = e.request(ctx, a.Action, body, len(input) > 0)
	}
	if r.interrupted(ctx) || r.Failure != "" {
		return r
	}

	output, ok := decodeOutput(data, a.OutputSchema, secrets)
	if !ok {
		r.Failure = Validation
		return r
	}
	if !r.interrupted(ctx) {
		r.Output = output
	}
	return r
}

func decodeOutput(data []byte, schema *workflow.Schema, secrets map[string]string) (any, bool) {
	if len(data) > maxOutput {
		return nil, false
	}
	var output any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if !utf8.Valid(data) || decoder.Decode(&output) != nil || len(bytes.Trim(data[decoder.InputOffset():], " \r\n\t")) != 0 || schema.Validate(output) != nil || containsSecret(output, secrets) {
		return nil, false
	}
	return output, true
}

func (e Executor) resolve(ctx context.Context, a Attempt) (map[string]any, map[string]string, Failure) {
	// Keep one consistent value per reference, scoped to this attempt.
	secrets := map[string]string{}
	missing := false
	input, err := a.Values.NodeInput(a.Input, a.InputSchema, func(name string) (string, bool) {
		if value, ok := secrets[name]; ok {
			return value, true
		}
		if e.Lookup != nil && ctx.Err() == nil {
			if value, ok := e.Lookup(name); ok && value != "" && utf8.ValidString(value) {
				secrets[name] = value
				return value, true
			}
		}
		missing = true
		return "", false
	})
	if missing {
		return nil, nil, Permission
	}
	if err != nil {
		return nil, nil, Validation
	}
	return input, secrets, ""
}

func (r *Result) interrupted(ctx context.Context) bool {
	switch ctx.Err() {
	case context.Canceled:
		r.Canceled = true
		r.Failure = ""
	case context.DeadlineExceeded:
		r.Failure = Timeout
	default:
		return false
	}
	return true
}

// Reject the entire output if even a key or part of a decoded string echoes
// a credential. Replacing it could invalidate a previously checked schema.
func containsSecret(value any, secrets map[string]string) bool {
	if len(secrets) == 0 {
		return false
	}
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if containsSecret(key, secrets) || containsSecret(item, secrets) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if containsSecret(item, secrets) {
				return true
			}
		}
	case string:
		for _, secret := range secrets {
			if strings.Contains(v, secret) {
				return true
			}
		}
	default:
		raw, _ := json.Marshal(v)
		return containsSecret(string(raw), secrets)
	}
	return false
}
