# Backend dependencies

[English](backend.md) · [日本語](backend.ja.md) · [Architecture](README.md)

`cmd/amida` dispatches Cobra commands. Client commands call the API. `internal/daemon` wires the server, workers, repositories and the Codex process and owns their shutdown order.

| Under `internal/` | Responsibility |
| --- | --- |
| `domain/{project,workflow,graph,execution,artifact}` | Values, identifiers and invariants |
| `engine` | Compute transitions from domain values |
| `application` | Coordinate use cases, transactions and ports |
| `scheduler`, `executor`, `action` | Claim work, run attempts and adapt each Action type |
| `api`, `cli` | Translate HTTP and command input |
| `infrastructure/{sqlite,filesystem,secret,codex}` | Implement external operations |

Define small Go interfaces where the operations are consumed. Keep generated transport and SQL types in adapters. The domain and engine never import drivers, HTTP handlers or Codex protocol types.
