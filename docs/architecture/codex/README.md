# Codex App Server integration

[English](README.md) · [日本語](README.ja.md) · [Architecture](../README.md)

One daemon owns one shared `codex app-server` child. The engine sees Agent as an Action. Only the Codex adapter handles protocol messages. The [official protocol guide](https://learn.chatgpt.com/docs/app-server) describes Codex behavior. The lifecycle, mappings and recovery choices below are Amida policy.

```mermaid
sequenceDiagram
    participant E as Executor
    participant A as Agent Action
    participant M as Codex Manager
    participant C as App Server
    E->>A: Input + Workspace + Attempt ID
    A->>M: Resolve session and settings
    M->>C: thread/start, resume or fork
    M->>C: turn/start
    opt Approval
        C->>M: Server request
        M->>E: waiting_approval
        E->>M: User decision
        M->>C: Response
    end
    C->>M: turn/completed
    M->>A: Status and final output
    A->>E: Validated result or error
```

## Integration boundaries

- [Lifecycle](lifecycle.md) and [protocol](protocol.md) cover startup, routing and shutdown.
- [Sessions](session.md), [Agent Action](agent-action.md) and [configuration](configuration.md) describe each attempt.
- [Approvals](approval.md), [recovery](recovery.md) and [observability](observability.md) describe operations during and after a run.

`internal/action/agent` owns input, output and Action settings. `internal/infrastructure/codex` owns the manager, process, client, transport, generated protocol, session, thread, turn, event, approval, recovery and usage handling.
