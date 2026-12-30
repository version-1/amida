# Configuration and identity

[English](configuration.md) · [日本語](configuration.ja.md) · [Architecture](../README.md) · [Codex](README.md)

Resolve model and reasoning effort independently. The nearest specified value wins in this order, from highest to lowest priority.

```text
Action > Graph > Workflow > Project > Daemon > Codex defaults
```

Use [`account/read` and `model/list`](https://learn.chatgpt.com/docs/app-server) to check availability and model effort options. Record the effective model and effort per attempt. Reject unavailable or incompatible selections before starting work. Never silently substitute another model.

## Avoiding inherited overrides

Codex can retain model, effort and working directory overrides across Turns. Capture the applicable Codex defaults before overriding them. Pass the resolved `model`, `effort` and workspace `cwd` on each Turn. When a required default cannot be resolved safely, report the configuration problem. The output schema is specific to one Turn.

## Local Codex policy

Use the installed user's Codex authentication, global settings, MCP and skills. Amida supplies no sandbox, network or approval overrides. Codex resolves its effective policy, which may also reflect managed or trusted project settings. Never copy Codex credentials into Amida's database.
