# Action execution

[English](executor.md) · [日本語](executor.ja.md) · [Architecture](README.md)

Each Node selects one Action through a registry of Go implementations. The executor receives the resolved inputs, workspace, attempt identity and cancellation context. The adapter returns output or a classified failure.

| Action | Boundary |
| --- | --- |
| Agent | [Codex adapter](codex/agent-action.md) starts a Turn |
| Graph | Start a child run and wait for its result without holding a worker |
| Command | Launch a local process with explicit arguments |
| HTTP | Make a cancellable request and classify the response |
| Human | Persist a request and wait for an answer or `wait_timeout` |

Validate input before invocation. Validate each output before deciding to retry. Retry is off by default. When enabled, timeout, transient and rate-limit failures are the standard candidates. Retain every attempt and withhold outgoing transitions until the Node result is final.

Start with local execution. Keep the adapter boundary suitable for later process plugins, remote or container execution and other CLI or API agent providers.
