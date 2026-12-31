package action

import (
	"context"
	"mime"
	"path/filepath"
	"strings"

	"github.com/version-1/amida/internal/artifact"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/internal/workflow"
	"github.com/version-1/amida/internal/workspace"
)

type Export struct{ Name, Path, From string }

func RegisterExports(ctx context.Context, service *artifact.Service, key store.RunKey, nodeID string, w workspace.Workspace, decls []Export, output any) (map[string]any, error) {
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
			item, err := service.Register(ctx, w, artifact.Output{RunKey: key, NodeRunID: nodeID, Path: path, MediaType: media})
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
