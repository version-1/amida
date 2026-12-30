# Projects and definitions

[English](project.md) · [日本語](project.ja.md) · [Architecture](README.md)

Register one directory per Project Instance. Git is optional. Store the shared Project UUID in `.amida/project.yaml`. Assign a local Instance UUID on registration and associate it with the path in SQLite. Two worktrees can share a Project ID while keeping separate histories, workspaces and local settings.

```text
.amida/
  project.yaml
  workflows/development.yaml
  graphs/review/
    draft/graph.yaml
    1.0.0/
      graph.yaml
      prompts/review.md
      schemas/result.json
      manifest.json
```

## Edit and publish

YAML and JSON files are authoritative. The UI saves through the daemon. Compare the original content hash before atomic replacement. A file watcher invalidates cached definitions after external edits.

Validate the draft before publishing to a new semantic version directory. Record SHA-256 hashes for all payload files except the manifest itself. Refuse overwrites and reject missing, changed or unexpected files before running. The manifest detects drift but cannot authenticate an author who can also replace it.

## Resolve once

Pin Shared Graphs by default. Resolve `latest` to the newest stable publication. Only development mode permits explicit Draft references, even in nested graphs. Record this mode independently of the binary build. Freeze resolved definitions, prompts and schemas for the run, including restarts.
