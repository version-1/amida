# Technology choices

[English](technology-stack.md) · [日本語](technology-stack.ja.md) · [Architecture](README.md)

| Responsibility | Technology |
| --- | --- |
| Daemon, CLI, HTTP, static assets | Go, Cobra, chi, `embed` |
| API contract and generation | OpenAPI, oapi-codegen, Orval |
| Database | SQLite (WAL), modernc.org/sqlite, sqlc, goose |
| Identifiers and diagnostics | UUID v7, slog, JSON Lines |
| Browser | TypeScript, React, Vite, React Router, React Flow |
| UI and state | Custom components, CSS Modules, TanStack Query, Zustand, Zod |
| Tooling | Bun, Makefile, GitHub Actions, Storybook |

## Sources of truth

OpenAPI defines the client-facing HTTP contract. JSON Schema describes workflow files and inputs/outputs. Zod owns browser-only validation. Generate SQL access from queries and schema migrations. Generate the [Codex protocol](codex/protocol.md) independently from the target Codex release.
