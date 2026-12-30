# System boundaries

[English](overview.md) · [日本語](overview.ja.md) · [Architecture](README.md)

One executable provides the CLI and daemon. The daemon is a modular monolith. The initial deployment needs neither an external database nor a distributed worker pool. The browser is the graphical client. There is no desktop application.

```mermaid
flowchart TB
  CLI -->|REST| API
  Browser -->|REST| API
  subgraph Daemon
    subgraph Engine
      Scheduler --> Transitions
    end
    API --> Scheduler
    Scheduler --> Store
    Scheduler --> Action
    Action -->|results| Scheduler
    API -->|read events| Store
    Action --> Client[Codex Client]
  end
  Store --> SQLite
  Action --> Workspace
  Client <-->|stdio| Codex[Codex App Server]
  API -->|SSE| Browser
  API -->|SSE| CLI
```

## From request to result

1. The API checks access. Resolve project files and freeze the run definition.
2. A single scheduler in the engine derives runnable Nodes from saved state. It starts each attempt in a goroutine when capacity permits.
3. Store state and events together in SQLite. The SSE handler reads committed events directly, including on reconnect.

The API, execution and storage boundaries allow later server deployments. Remote workers, container isolation and PostgreSQL are future options.
