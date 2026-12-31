package action

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"mime"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/artifact"
	"github.com/version-1/amida/internal/codex"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

type export struct{ Name, Path, From string }

type AgentPlan struct {
	prompt      string
	schema      json.RawMessage
	validator   *workflow.Schema
	exports     []export
	session     string
	settings    codex.Settings
	bindings    workflow.Bindings
	inputSchema *workflow.Schema
}

var outputRef = regexp.MustCompile(`^\$\{output(\.[A-Za-z_][A-Za-z0-9_-]*)+\}$`)

// CompileAgent reads a Node from workflow.Freeze, which checks prompt XOR
// prompt_file and embeds Markdown and external schemas before the first try.
func CompileAgent(node json.RawMessage) (*AgentPlan, error) {
	var n struct {
		Action struct {
			Type, Prompt, Model string
			File                json.RawMessage `json:"prompt_file"`
			Effort              string          `json:"reasoning_effort"`
			Session             struct{ Name string }
		}
		Input       workflow.Bindings
		InputSchema json.RawMessage `json:"input_schema"`
		Output      json.RawMessage
		Artifacts   []export
	}
	if !utf8.Valid(node) || json.Unmarshal(node, &n) != nil || n.Action.Type != "agent" || strings.TrimSpace(n.Action.Prompt) == "" || n.Action.File != nil {
		return nil, workflow.ErrInvalid
	}
	var doc map[string]any
	d := json.NewDecoder(bytes.NewReader(n.Output))
	d.UseNumber()
	if d.Decode(&doc) != nil || doc == nil {
		return nil, workflow.ErrInvalid
	}
	validator, err := workflow.CompileSchema(doc)
	if err != nil {
		return nil, err
	}
	if !validator.AllowsObjectRoot() {
		return nil, workflow.ErrInvalid
	}
	p := &AgentPlan{
		prompt: n.Action.Prompt, schema: n.Output, validator: validator,
		exports: n.Artifacts, session: n.Action.Session.Name, bindings: n.Input,
		settings: codex.Settings{Model: n.Action.Model, Effort: n.Action.Effort},
	}
	if n.InputSchema != nil {
		var in any
		d = json.NewDecoder(bytes.NewReader(n.InputSchema))
		d.UseNumber()
		if d.Decode(&in) != nil {
			return nil, workflow.ErrInvalid
		}
		p.inputSchema, err = workflow.CompileSchema(in)
		if err != nil {
			return nil, err
		}
	}
	names := map[string]bool{}
	for _, x := range p.exports {
		if x.Name == "" || names[x.Name] || (x.Path == "") == (x.From == "") || x.From != "" && !outputRef.MatchString(x.From) || x.Path != "" && !filePath(x.Path) {
			return nil, workflow.ErrInvalid
		}
		names[x.Name] = true
	}
	return p, nil
}

type AgentRun struct {
	Attempt   AgentAttempt
	RunID     uuid.UUID
	Workspace workspace.Workspace
	Values    *workflow.Values
}

type AgentTurn struct {
	original AgentAttempt
	*codex.ActiveTurn
	events        codex.TurnResult
	diagnostics   *codex.Diagnostics
	diagnosticErr error
	plan          *AgentPlan
	files         *artifact.Service
	work          workspace.Workspace
	source        artifact.Output
	secrets       map[string]string
}

// StartAgent resolves transient inputs again for each attempt. The dispatcher
// must persist the terminal Result before calling ActiveTurn.Complete.
func (e Executor) StartAgent(ctx context.Context, p *AgentPlan, run AgentRun, server *codex.Supervisor, db *store.Store, checkpoint func() error) (*AgentTurn, error) {
	a := run.Attempt
	if p == nil || p.validator == nil || run.Values == nil || run.RunID == uuid.Nil || a.Turn.AttemptID == "" || run.Workspace.Path() == "" {
		return nil, workflow.ErrInvalid
	}
	input, secrets, failure := e.resolve(ctx, Attempt{Values: run.Values, Input: p.bindings, InputSchema: p.inputSchema})
	if failure == Permission {
		return nil, fs.ErrPermission
	}
	if failure != "" {
		return nil, workflow.ErrInvalid
	}
	t := &AgentTurn{plan: p, files: artifact.New(db), work: run.Workspace, secrets: secrets,
		source: artifact.Output{RunKey: store.RunKey{InstanceID: a.InstanceID, RunID: run.RunID}, NodeRunID: a.NodeRunID, MediaType: "application/octet-stream"}}
	resolved, err := t.copyInputs(ctx, input, map[uuid.UUID]string{})
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(resolved)
	if err != nil {
		return nil, err
	}
	item, err := json.Marshal(map[string]string{"type": "text", "text": p.prompt + "\n\nInput (JSON):\n" + string(body)})
	if err != nil {
		return nil, err
	}
	a.RunID = run.RunID.String()
	a.Session = p.session
	a.Turn = codex.TurnRequest{AttemptID: a.Turn.AttemptID, Cwd: t.work.Path(), Action: p.settings, Input: []json.RawMessage{item}, OutputSchema: bytes.Clone(p.schema)}
	t.diagnostics = server.Diagnostics(t.source.RunKey, a.GraphRunID, a.NodeRunID, secrets)
	a.Turn.Diagnostics = t.diagnostics
	t.original = a
	t.ActiveTurn, err = a.Start(ctx, server, db, checkpoint)
	if err != nil {
		return nil, err
	}
	t.events = codex.TurnResult{Scope: t.Scope, Generation: t.Generation, AttemptID: a.Turn.AttemptID}
	return t, nil
}

func (t *AgentTurn) copyInputs(ctx context.Context, v any, paths map[uuid.UUID]string) (any, error) {
	var err error
	switch x := v.(type) {
	case map[string]any:
		if raw, ok := x["artifact_id"]; ok && len(x) == 1 {
			name, _ := raw.(string)
			id, err := uuid.Parse(name)
			if err != nil {
				return nil, workflow.ErrInvalid
			}
			if path, ok := paths[id]; ok {
				return path, nil
			}
			path := "input-" + uuid.NewString()
			if err = t.files.Copy(ctx, t.source.RunKey, id, t.work, path); err != nil {
				return nil, err
			}
			t.source.Inputs = append(t.source.Inputs, id)
			paths[id] = path
			return path, nil
		}
		x = maps.Clone(x)
		v = x
		for _, k := range slices.Sorted(maps.Keys(x)) {
			x[k], err = t.copyInputs(ctx, x[k], paths)
			if err != nil {
				return nil, err
			}
		}
	case []any:
		x = slices.Clone(x)
		v = x
		for i, value := range x {
			x[i], err = t.copyInputs(ctx, value, paths)
			if err != nil {
				return nil, err
			}
		}
	}
	return v, nil
}

type AgentResult struct {
	Result
	Artifacts map[string]any
}

// Accept returns exactly one classified result for the retry decision.
func (t *AgentTurn) Accept(ctx context.Context, event codex.Event) (AgentResult, bool) {
	durable := context.WithoutCancel(ctx)
	if t.diagnostics != nil && t.events.Matches(event) && t.diagnosticErr == nil {
		t.diagnosticErr = t.diagnostics.Record(durable, event)
	}
	result, done := t.accept(ctx, event)
	if done && t.diagnostics != nil {
		status := "succeeded"
		if result.Canceled {
			status = "cancelled"
		} else if result.Failure != "" {
			status = "failed"
		}
		t.diagnosticErr = errors.Join(t.diagnosticErr, t.diagnostics.Finish(durable, status, string(result.Failure)))
	}
	return result, done
}

func (t *AgentTurn) Complete(ctx context.Context) error {
	return errors.Join(t.diagnosticErr, t.ActiveTurn.Complete(ctx))
}

func (t *AgentTurn) accept(ctx context.Context, event codex.Event) (AgentResult, bool) {
	out, done := t.events.Accept(event)
	if !done {
		return AgentResult{}, false
	}
	r := AgentResult{Result: Result{AttemptID: t.events.AttemptID}}
	if r.interrupted(ctx) {
		return r, true
	}
	switch out.Status {
	case "interrupted":
		r.Canceled = true
	case "failed":
		r.Failure = Execution
	case "completed":
		value, ok := decodeOutput([]byte(out.Text), t.plan.validator, t.secrets)
		if _, object := value.(map[string]any); !ok || !object {
			r.Failure = Validation
			break
		}
		refs, err := t.publish(ctx, value)
		if err != nil {
			if !r.interrupted(ctx) {
				r.Failure = Execution
				if errors.Is(err, artifact.ErrUnsafe) || errors.Is(err, workflow.ErrInvalid) {
					r.Failure = Validation
				}
			}
			break
		}
		r.Output, r.Artifacts = value, refs
	default:
		r.Failure = Validation
	}
	return r, true
}

func filePath(s string) bool { return fs.ValidPath(s) && s != "." && !strings.ContainsAny(s, "\\\x00") }

func (x export) paths(output any) ([]string, bool, error) {
	if x.Path != "" {
		return []string{x.Path}, false, nil
	}
	v := output
	for key := range strings.SplitSeq(strings.TrimSuffix(strings.TrimPrefix(x.From, "${output."), "}"), ".") {
		obj, _ := v.(map[string]any)
		v = obj[key]
	}
	list, ok := v.([]any)
	if !ok {
		return nil, false, workflow.ErrInvalid
	}
	paths := make([]string, len(list))
	for i, entry := range list {
		paths[i], _ = entry.(string)
	}
	return paths, true, nil
}

func (t *AgentTurn) publish(ctx context.Context, value any) (map[string]any, error) {
	var outputs []artifact.Output
	type group struct {
		name     string
		count    int
		multiple bool
	}
	var groups []group
	for _, x := range t.plan.exports {
		paths, multiple, err := x.paths(value)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			if !filePath(path) {
				return nil, workflow.ErrInvalid
			}
			file := t.source
			file.Path = path
			if media := mime.TypeByExtension(filepath.Ext(path)); media != "" {
				file.MediaType = media
			}
			outputs = append(outputs, file)
		}
		groups = append(groups, group{x.Name, len(paths), multiple})
	}
	files, err := t.files.RegisterBatch(ctx, t.work, outputs)
	if err != nil {
		return nil, err
	}
	refs := map[string]any{}
	for _, g := range groups {
		items := make([]any, g.count)
		for i, file := range files[:g.count] {
			items[i] = map[string]any{"artifact_id": file.ID.String()}
		}
		files = files[g.count:]
		if g.multiple {
			refs[g.name] = items
		} else {
			refs[g.name] = items[0]
		}
	}
	return refs, nil
}
