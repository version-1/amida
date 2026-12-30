# System boundaries

[English](overview.md) · [日本語](overview.ja.md) · [Architecture](README.md)

One executable provides the CLI and daemon. The daemon is a modular monolith. The initial deployment needs neither an external database nor a distributed worker pool. The browser is the graphical client. There is no desktop application.

```mermaid
flowchart TB
  CLI -->|REST| API
  Browser -->|REST| API
  subgraph Daemon
    API --> Application
    Application --> Engine
    Application --> Repository
    Scheduler --> Repository
    Scheduler --> Executor
    Executor -->|results| Application
    Publisher -->|read events| Repository
    Executor --> Agent
  end
  Repository --> SQLite
  Executor --> Workspace
  Agent <-->|stdio| Codex[Codex App Server]
  Publisher -->|SSE| Browser
  Publisher -->|SSE| CLI
```

## From request to result

1. The API checks access. The application resolves project files and freezes the run definition.
2. The engine decides which work is ready. The application commits state, queued work and events together.
3. The scheduler assigns work. The executor reports results through the same application boundary. Clients can replay events after reconnecting.

The API, execution and storage boundaries allow later server deployments. Remote workers, container isolation and PostgreSQL are future options.
