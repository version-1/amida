# Amida

Amida is a tool under development for building workflows with Graph Engineering.
Its intended uses include software development, video editing, and article writing.

The [conceptual design](docs/design/README.md) uses testing and review to show how to structure and run a workflow.

The [architecture guide](docs/architecture/README.md) explains how the local daemon runs workflows, stores results and coordinates with Codex App Server.

See the [design system](DESIGN.md) for the screen inventory and the [gallery](docs/design/media/README.md) for mockups and a walkthrough.

## Run locally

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
Run `make check-api` to compare generated files with the Git index and `make test` to verify [shared fixtures](api/fixtures) in Go and TypeScript.
