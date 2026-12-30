# Files and artifacts

[English](storage.md) · [日本語](storage.ja.md) · [Architecture](README.md)

Keep user data under `~/.amida/`, separate from each project's versioned definitions.

| Path | Contents |
| --- | --- |
| `config.yaml`, `amida.db` | Daemon settings and [durable state](persistence.md) |
| `workspaces/` | Mutable files scoped by instance and run |
| `artifacts/` | Immutable content addressed by digest |
| `logs/`, `run/` | JSON Lines logs and transient process files |

## Isolation and publication

Create a root workspace for each run. Child graphs inherit it unless configured to isolate. Snapshot only when multiple edges match, even if one worker is available. A single matching edge continues in place. At a join use the original workspace and explicitly import selected outputs.

Validate and stage bytes before committing a reference. Assign a logical Artifact ID with instance, producing Node Run and input lineage. Identical content may share storage without sharing access rights. Reconcile unreferenced files after interrupted writes. Cache reuse requires explicit opt-in.
