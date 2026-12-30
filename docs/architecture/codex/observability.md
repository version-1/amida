# Usage and diagnostics

[English](observability.md) · [日本語](observability.ja.md) · [Architecture](../README.md) · [Codex](README.md)

Correlate each attempt with its Workflow Run, Graph Run, Node Run, Thread, Turn and process generation. Record timestamps, effective model and effort, final status and classified errors. Keep large tool output in redacted JSON Lines logs, separate from state events.

## Accounting

Use [`thread/tokenUsage/updated`](https://learn.chatgpt.com/docs/app-server) when available. Preserve reported input, output, cached input and reasoning counts separately. Attribute only confirmed Turn usage. Mark unavailable data as unknown.

Store token counts per attempt, including retries. Avoid double counting cumulative updates. Defer pricing and cost estimates.
