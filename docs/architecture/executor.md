# Action execution

[English](executor.md) · [日本語](executor.ja.md) · [Architecture](README.md)

Dispatch by Action type with a static Go switch in `internal/action`. Reject unknown types during validation. Each implementation receives resolved inputs, workspace, attempt ID and cancellation context and returns output or a classified failure.

| Action | Boundary |
| --- | --- |
| Agent | [Codex adapter](codex/agent-action.md) starts a Turn |
| Graph | Start a child run and release the execution slot while waiting |
| Command | Launch a local process with explicit arguments |
| HTTP | Make a cancellable request and classify the response |
| Human | Persist a request and wait for an answer or `wait_timeout` |

Validate input before invocation. Validate each output before deciding to retry. Retry is off by default. When enabled, timeout, transient and rate-limit failures are the standard candidates. Retain every attempt and withhold outgoing transitions until the Node result is final.

Initially run only local built-ins. Defer plugin processes, containers and remote executors.
