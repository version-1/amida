# Projects and definitions

[English](project.md) · [日本語](project.ja.md) · [Architecture](README.md)

Register one directory per Project Instance. Git is optional. Store the shared Project UUID in `.amida/project.yaml`. Assign a local Instance UUID on registration and associate it with the path in SQLite. Two worktrees can share a Project ID while keeping separate histories, workspaces and local settings.

```text
.amida/
  project.yaml
  workflows/development.yaml
  graphs/review/
    graph.yaml
    prompts/review.md
    schemas/result.json
```

## Read, edit and run

YAML and JSON files are authoritative. Read them on demand when opening a definition and starting a run. There is no persistent definition cache or file watcher. Compare the original content hash before atomic replacement so an external edit can be detected on save.

Reference Shared Graphs by file path. Resolve nested definitions, prompts and schemas once at run start. Persist their contents in the run snapshot. Restarting a run uses the same snapshot even after a file changes.

## Deferred publication workflow

Introduce Draft, Publish, semantic version directories, version pinning and `latest` together. At that stage, restrict Draft runs to development mode and verify published files with a SHA-256 manifest. The edit conflict check above is independent of publication.
