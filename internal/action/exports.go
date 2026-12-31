package action

import (
	"context"
	"maps"
	"mime"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/version-1/amida/internal/artifact"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

type Export struct{ Name, Path, From string }

// Resolve only non-secret bindings for provenance. Array order is significant.
func (a Attempt) inputIDs() ([]uuid.UUID, error) {
	var ids []uuid.UUID
	var visit func(any) error
	visit = func(value any) error {
		switch v := value.(type) {
		case map[string]any:
			if raw, ok := v["artifact_id"]; ok && len(v) == 1 {
				str, _ := raw.(string)
				id, err := uuid.Parse(str)
				if err != nil {
					return err
				}
				ids = append(ids, id)
				return nil
			}
			for _, k := range slices.Sorted(maps.Keys(v)) {
				if err := visit(v[k]); err != nil {
					return err
				}
			}
		case []any:
			for _, item := range v {
				if err := visit(item); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(a.Input)) {
		binding := a.Input[key]
		if obj, ok := binding.(map[string]any); ok && obj["secret"] != nil {
			continue
		}
		one, err := a.Values.NodeInput(workflow.Bindings{key: binding}, nil, nil)
		if err != nil {
			return nil, err
		}
		if err = visit(one[key]); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func (a Attempt) RegisterExports(ctx context.Context, service *artifact.Service, key store.RunKey, nodeID string, w workspace.Workspace, decls []Export, output any) (map[string]any, error) {
	inputs, err := a.inputIDs()
	if err != nil {
		return nil, err
	}
	refs := map[string]any{}
	for _, decl := range decls {
		paths := []any{decl.Path}
		if decl.From != "" {
			value := output
			for _, name := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(decl.From, "${output."), "}"), ".") {
				obj, _ := value.(map[string]any)
				value = obj[name]
			}
			var ok bool
			paths, ok = value.([]any)
			if !ok {
				return nil, workflow.ErrInvalid
			}
		}
		items := make([]any, 0, len(paths))
		for _, raw := range paths {
			path, ok := raw.(string)
			if !ok {
				return nil, workflow.ErrInvalid
			}
			media := mime.TypeByExtension(filepath.Ext(path))
			if media == "" {
				media = "application/octet-stream"
			}
			item, err := service.Register(ctx, w, artifact.Output{RunKey: key, NodeRunID: nodeID, Path: path, MediaType: media, Inputs: inputs})
			if err != nil {
				return nil, err
			}
			items = append(items, map[string]any{"artifact_id": item.ID.String()})
		}
		if decl.From != "" {
			refs[decl.Name] = items
		} else {
			refs[decl.Name] = items[0]
		}
	}
	return refs, nil
}
