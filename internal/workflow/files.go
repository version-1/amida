package workflow

import (
	"io/fs"
	"path"
	"strings"
)

// FileKind identifies editable project files by their .amida-relative path.
// JSON definitions and schemas use the same extension, so schemas live in
// schemas/ or use the .schema.json suffix.
func FileKind(name string) string {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") {
		return ""
	}
	group, rest, ok := strings.Cut(name, "/")
	if !ok || (group != "workflows" && group != "graphs") || strings.HasPrefix(rest, ".") || strings.Contains(rest, "/.") {
		return ""
	}
	switch path.Ext(name) {
	case ".md":
		return "markdown"
	case ".json":
		if strings.Contains(name, "/schemas/") || strings.HasSuffix(name, ".schema.json") {
			return "schema"
		}
	case ".yaml", ".yml":
	default:
		return ""
	}
	if group == "graphs" {
		return "graph"
	}
	return "workflow"
}
