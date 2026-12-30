# Build and release

[English](build-and-release.md) · [日本語](build-and-release.ja.md) · [Architecture](README.md)

Use Makefile targets as common entry points for local development and GitHub Actions. Keep generation reproducible with pinned tools and dependency locks.

1. Regenerate API, SQL and Codex bindings. Check for drift.
2. Run golangci-lint, Biome, type checks and [tests](testing.md).
3. Use Bun and Vite to build the UI before compiling Go. Embed the static assets in the CLI/daemon binary.
4. Smoke-test the binary with a fresh data directory. Verify that the UI and non-Agent work remain available without Codex.

Build development binaries from `develop` and release binaries from `main` after promotion. End users need no frontend toolchain. Agent Actions require a compatible, separately installed Codex CLI.
