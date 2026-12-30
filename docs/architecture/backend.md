# Backend dependencies

[English](backend.md) · [日本語](backend.ja.md) · [Architecture](README.md)

Keep Go packages organized by feature. The CLI calls the HTTP API. Only the daemon assembles the engine, store, executors and shared Codex child.

```text
cmd/amida/
internal/
  workflow/
  engine/
  action/
  codex/
  project/
  workspace/
  artifact/
  store/
  api/
  cli/
  daemon/
```

| Package | Responsibility |
| --- | --- |
| `workflow` | Definition types, parsing and validation |
| `engine` | State transitions, scheduling and recovery decisions |
| `action` | Dispatch and run built-in Actions, validate results |
| `codex` | [App Server client](codex/README.md) and protocol translation |
| `project` | Project registration, instances and file references |
| `workspace`, `artifact` | Mutable work directories and immutable output files respectively |
| `store` | SQLite, sqlc queries and transactions |
| `api`, `cli`, `daemon` | REST/SSE, commands and process lifecycle respectively |

Keep transition logic independent of I/O within `engine`. Its scheduler coordinates persistence and execution. Keep generated SQL and protocol types inside their owning packages. Introduce small consumer interfaces only where needed.
