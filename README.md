# Amida

Amida is a tool under development for building workflows with Graph Engineering.
Its intended uses include software development, video editing, and article writing.

The [conceptual design](docs/design/README.md) uses testing and review to show how to structure and run a workflow.

The [architecture guide](docs/architecture/README.md) explains how the local daemon runs workflows, stores results and coordinates with Codex App Server.

See the [design system](DESIGN.md) for the screen inventory and the [gallery](docs/design/media/README.md) for mockups and a walkthrough.

## Run the binary

Download the Linux x86-64 artifact from a successful **Verify Amida** run and unzip it.
Use `amida-development-linux-amd64` from `develop` or `amida-release-linux-amd64` from `main`.
Run `chmod +x amida`, then `./amida --port 0` and open the printed URL. Press Ctrl+C to stop.
The UI is embedded. You need neither Bun nor Node.js at runtime. Only Agent actions require a compatible Codex CLI.
CI stores artifacts in GitHub Actions without publishing a release.

## Build from source

Install Make and the Go, Bun and Node.js versions in [.tool-versions](.tool-versions).
Run `make build` to embed the UI, then run `./bin/amida` and open the printed URL.
The default is `http://127.0.0.1:8080`. Use `--port 0` to select a free port.
The binary alone serves the welcome screen. Press Ctrl+C to stop.

For development, run `make dev` in another terminal. Vite forwards `/api/`, including SSE, to the daemon.
For a custom port, use a command such as `AMIDA_DAEMON_URL=http://127.0.0.1:9000 make dev`.

Run `make test` for Go tests (including a binary restart) and Vitest.
Use `make test-go` or `make test-web` to run each suite separately.

## HTTP contract

Update [OpenAPI](api/openapi.yaml) for REST and SSE changes. Run `make generate-api` to regenerate Go server types, the TypeScript client and Zod schemas.
The [SSE reader](web/src/api/events.ts) validates the JSON in each frame.
Run `make check-api` to compare the working tree with fresh output in a temporary directory and `make test` to verify [shared fixtures](api/fixtures) in Go and TypeScript.

## Verify a clean checkout

From the repository root, run `make verify` with the build tools above. The first run downloads dependencies.
When the Codex adapter is present, also install `npm install -g @openai/codex@0.180.0` for schema generation. No sign-in is needed.
Pull requests and pushes to `develop` and `main` run the same checks.

- `make check-generated` compares API output and, when present, sqlc and Codex output. A mismatch fails the check. Run `make generate`, review the diff, remove obsolete files and commit the generated files with their inputs.
- `make verify` also runs Biome, TypeScript, golangci-lint, Go tests and Vitest. Vite builds the UI before Go embeds it.
- `make smoke` runs just the binary restart test after building. It copies the executable alone, starts with an empty home and search path, checks HTML, JS, CSS and health, then restarts on the same port.

Add non-Agent scenarios as Go tests using `AMIDA_BINARY` to include them in `make test-go`.
Adding `web/playwright.config.*` enables the Chromium installation and `test:e2e` package script in `make verify`. The script receives the same binary path.
