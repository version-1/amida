# Trust and access

[English](security.md) · [日本語](security.ja.md) · [Architecture](README.md)

Bind to loopback by default. Authenticate the CLI with a local token. Use a protected session cookie for the browser. Validate Host and Origin as appropriate and require CSRF protection for browser mutations. Authorize SSE, artifact reads and approval responses against the same instance boundary as REST operations.

## Before running a project

- Require explicit trust for executable project content. A matching hash alone grants no trust. Pass commands as argument arrays and avoid implicit shells.
- Resolve file references within their allowed roots. Check actual targets, including symbolic links. Reject escapes before reading prompts, schemas or artifacts.
- Prefer the OS keychain. Store only secret references in definitions and snapshots. Redact credentials before logging or streaming. Never fall back to plaintext storage.

Workspace separation prevents accidental edits across branches. It provides no OS sandbox. Codex enforces its own [effective policy](codex/configuration.md). Review that policy before trusting a project.
