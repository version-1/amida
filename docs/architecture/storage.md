# Files and artifacts

[English](storage.md) · [日本語](storage.ja.md) · [Architecture](README.md)

Keep user data under `~/.amida/`, separate from each project's versioned definitions.

| Path | Contents |
| --- | --- |
| `config.yaml`, `amida.db` | Daemon settings and [durable state](persistence.md) |
| `workspaces/` | Mutable files scoped by instance and run |
| `artifacts/<instance-id>/<artifact-id>/` | Immutable files stored by Artifact ID |
| `logs/`, `run/` | JSON Lines logs and transient process files |

## Isolation and publication

Create one workspace per run. Child graphs inherit it unless isolated explicitly. When multiple edges match, copy the parent directory into a separate directory per branch before any branch starts, even with one execution slot. Defer optimized snapshots. A single match continues in place. At the All join, return to the parent without merging files.

Validate the file, allocate a new Artifact ID and save the bytes before committing the reference and lineage. Never overwrite an existing ID. Reconcile orphaned files after an interrupted write. The initial store does not deduplicate content or reuse cached execution results.
