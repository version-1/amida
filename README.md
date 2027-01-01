# Amida

[English](README.md) · [日本語](README.ja.md)

Amida is a local workflow tool that connects shell commands, Codex agents, and human decisions. For example, you can send failed tests back for a fix, then run code review and documentation checks in parallel once the tests pass.

**Under development.** Release builds come from `main` and development builds from `develop`.

[![Workflow editor design preview showing tasks and their connections](docs/design/media/base.png)](docs/design/media/README.md)

*Design mockup · [View the gallery and walkthrough](docs/design/media/README.md)*

## Features

- Edit workflows in the browser and store their definitions as YAML.
- Branch on results, retry failed tasks, and wait for parallel tasks to finish.
- Follow runs from the CLI, respond to approval requests, and download artifacts.

## Installation

Choose one method. Both install `amida` in `~/.local/bin`. The binary includes the web UI. Only Agent Actions require Codex CLI.

### Install Amida v0.1.0

Choose the archive for your OS and CPU from [GitHub Releases](https://github.com/version-1/amida/releases/tag/v0.1.0). Run these commands in an empty directory to download the archive and checksums, verify the download, and install Amida.

```sh
(
  set -e
  case "$(uname -s)-$(uname -m)" in
    Darwin-arm64) platform=darwin-arm64 ;;
    Darwin-x86_64) platform=darwin-amd64 ;;
    Linux-aarch64) platform=linux-arm64 ;;
    Linux-x86_64) platform=linux-amd64 ;;
    *) echo "Unsupported platform" >&2; exit 1 ;;
  esac
  url=https://github.com/version-1/amida/releases/download/v0.1.0
  archive="amida-v0.1.0-$platform.tar.gz"
  curl -fLO "$url/$archive"
  curl -fLO "$url/SHA256SUMS"
  if command -v sha256sum >/dev/null; then
    grep -F "  $archive" SHA256SUMS | sha256sum -c -
  else
    grep -F "  $archive" SHA256SUMS | shasum -a 256 -c -
  fi
  tar -xzf "$archive" amida
  mkdir -p "$HOME/.local/bin"
  install -m 755 ./amida "$HOME/.local/bin/amida"
)
```

### Build from the develop branch

Install Git and Make. On macOS, you can use `xcode-select --install`. Use the Go, Bun, and Node.js versions listed in `.tool-versions` in your clone.

If GitHub lists a `develop` branch, clone it as shown below. If it is unpublished and you have a local `develop` branch, run `git switch develop` in your existing clone and start at `make build`.

```sh
git clone --branch develop https://github.com/version-1/amida.git
cd amida
make build
mkdir -p "$HOME/.local/bin"
install -m 755 ./bin/amida "$HOME/.local/bin/amida"
```

## Quick start

If `~/.local/bin` is missing from your `PATH`, run `export PATH="$HOME/.local/bin:$PATH"` in each terminal below.

In **terminal 1**, create an empty directory and start the project manager.

```sh
mkdir "$HOME/amida-demo" && cd "$HOME/amida-demo" &&
amida --manage-projects
```

In **terminal 2**, create and register the demo project. Use the fixed UUID below only for this example.

```sh
cd "$HOME/amida-demo" &&
mkdir .amida &&
printf '%s\n' 'id: 01952754-03ad-772d-9dd7-41337c36f397' > .amida/project.yaml
amida project register "$(pwd -P)"
amida project list
```

Find the entry for `amida-demo` and copy its `instanceId`. You’ll use it to run the example below.

## Run your first workflow

This example runs `/bin/echo` locally and publishes its JSON output. It needs no Codex account or external service.

In **terminal 1**, press Ctrl+C to stop the project manager. From the demo directory, start Amida for this project.

```sh
amida --instance "$(pwd -P)"
```

In **terminal 2**, save the workflow.

```sh
cd "$HOME/amida-demo"
mkdir -p .amida/workflows/hello
cat > .amida/workflows/hello/run.yaml <<'YAML'
name: hello
root:
  input: {type: object}
  output: {type: object}
  publish:
    result: ${nodes.greet.output.result}
  start: greet
  nodes:
    - id: greet
      action:
        type: command
        command: /bin/echo
        args: ['{"result":"Hello, Amida!"}']
YAML
```

Trust allows workflows to execute commands on your machine. Review the file first and grant trust only to the demo project. The server takes a directory path, while CLI subcommands take the `instanceId` from `project list`. Replace the placeholders in angle brackets with the returned values.

```sh
INSTANCE_ID='<instanceId>'
amida project trust --instance "$INSTANCE_ID"
amida workflow list --instance "$INSTANCE_ID"
```

Use `workflowId` and `version` from the workflow list to start a run.

```sh
amida run start '<workflowId>' '<version>' --instance "$INSTANCE_ID"
```

Use the returned `runId` to check the result.

```sh
amida run status '<runId>' --instance "$INSTANCE_ID"
```

When `status` is `succeeded`, `output.result` contains `Hello, Amida!`. Press Ctrl+C in terminal 1 to stop Amida.

## Configuration and troubleshooting

- **Port 8080 in use?** Add `--port 0` when starting the server. Use the port printed in the URL for every CLI request, for example `amida project list --port 9000` if Amida chose 9000.
- **Project missing?** Check `amida project list` in management mode. Amida keeps registrations in `~/.amida` and workflow files in the project’s `.amida/workflows/` directory.
- **Need help?** Run `amida --help` or `amida run --help`.

## Documentation

- [Workflow concepts and the testing and review example](docs/design/README.md)
- [Architecture, local execution, and storage](docs/architecture/README.md)
- [Codex App Server integration](docs/architecture/codex/README.md)

## Contributing

Report bugs and suggest features in [Issues](https://github.com/version-1/amida/issues). For bugs, include your OS, build or commit, steps to reproduce, and the expected and actual results.

Branch from `develop` and target `develop` with your pull request. Run `make test` from the repository root.

<details>
<summary>Development server, code generation, and CI checks</summary>

For development, run `make dev` in another terminal. Vite forwards `/api/`, including SSE, to the daemon.
For a custom port, use a command such as `AMIDA_DAEMON_URL=http://127.0.0.1:9000 make dev`.

Run `make test` for Go tests (including a binary restart) and Vitest.
Use `make test-go` or `make test-web` to run each suite separately.

### HTTP contract

Update [OpenAPI](api/openapi.yaml) for REST and SSE changes. Run `make generate-api` to regenerate Go server types, the TypeScript client and Zod schemas.
The [SSE reader](web/src/api/events.ts) validates the JSON in each frame.
Run `make check-api` to compare the working tree with fresh output in a temporary directory and `make test` to verify [shared fixtures](api/fixtures) in Go and TypeScript.

### Verify a clean checkout

From the repository root, run `make verify` with the build tools above. The first run downloads dependencies.
When the Codex adapter is present, also install `npm install -g @openai/codex@0.180.0` for schema generation. No sign-in is needed.
Pull requests and pushes to `develop` and `main` run the same checks.

- `make check-generated` compares API output and, when present, sqlc and Codex output. A mismatch fails the check. Run `make generate`, review the diff, remove obsolete files and commit the generated files with their inputs.
- `make verify` also runs Biome, TypeScript, golangci-lint, Go tests and Vitest. Vite builds the UI before Go embeds it.
- `make smoke` runs just the binary restart test after building. It copies the executable alone, starts with an empty home and search path, checks HTML, JS, CSS and health, then restarts on the same port.

Add non-Agent scenarios as Go tests using `AMIDA_BINARY` to include them in `make test-go`.
Adding `web/playwright.config.*` enables the Chromium installation and `test:e2e` package script in `make verify`. The script receives the same binary path.

</details>

## License

This repository does not yet specify a license.
