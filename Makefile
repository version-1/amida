.PHONY: build web-build install dev test test-go test-web

build: web-build
	go build -o bin/amida ./cmd/amida

install:
	cd web && bun install --frozen-lockfile

web-build: install
	cd web && bun run build

dev: install
	cd web && bun run dev

test: check-store test-go test-web

test-go: build
	AMIDA_BINARY="$(CURDIR)/bin/amida" go test -count=1 ./...

test-web: install
	cd web && bun run test

.PHONY: generate-store check-store
generate-store:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0 generate

check-store:
	@mkdir -p .tmp
	@set -eu; dir=$$(mktemp -d .tmp/sqlc.XXXXXXXX); \
	trap 'rm -rf "$$dir"' EXIT; \
	mkdir -p "$$dir/internal/store"; \
	cp -R sqlc.yaml migrations "$$dir/"; \
	cp internal/store/queries.sql internal/store/profiles.sql "$$dir/internal/store/"; \
	$(MAKE) -C "$$dir" -f "$(CURDIR)/Makefile" generate-store; \
	diff -ru internal/store/internal/db "$$dir/internal/store/internal/db"

.PHONY: generate-api check-api

generate-api: install
	$(MAKE) write-api

.PHONY: write-api
write-api:
	go tool oapi-codegen -package api -generate types,chi-server -o internal/api/generated.go api/openapi.yaml
	cd web && bun run orval && bun run prettier --write src/generated

check-api: install
	@mkdir -p .tmp
	@set -eu; dir=$$(mktemp -d .tmp/openapi.XXXXXXXX); \
	trap 'rm -rf "$$dir"' EXIT; \
	mkdir -p "$$dir/internal/api" "$$dir/web/src"; \
	cp web/src/download.ts "$$dir/web/src/"; \
	cp -R api go.mod go.sum "$$dir/"; \
	cp web/orval.config.ts web/event-schema.cjs web/package.json "$$dir/web/"; \
	ln -s "$(CURDIR)/web/node_modules" "$$dir/web/node_modules"; \
	$(MAKE) -C "$$dir" -f "$(CURDIR)/Makefile" write-api; \
	diff -u internal/api/generated.go "$$dir/internal/api/generated.go"; \
	diff -ru web/src/generated "$$dir/web/src/generated"

.PHONY: generate check-generated lint-go lint-web typecheck verify smoke
generate: generate-api
check-generated: check-api

# The store and Codex adapters land independently of the API.
ifneq ($(wildcard sqlc.yaml internal/store),)
generate: generate-store
check-generated: check-store
endif

ifneq ($(wildcard internal/codex),)
generate:
	go generate ./internal/codex
check-generated:
	node internal/codex/protocol/generate.mjs --check
endif

lint-go: web-build
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./...

lint-web: install
	cd web && bunx @biomejs/biome@2.3.11 lint src *.ts *.cjs

typecheck: install
	cd web && bun run tsc --noEmit

smoke: build
	AMIDA_BINARY="$(CURDIR)/bin/amida" go test -v -count=1 -run '^TestBinaryRestart$$' ./cmd/amida

verify: check-generated lint-web typecheck lint-go test

ifneq ($(wildcard web/playwright.config.*),)
verify: test-e2e
.PHONY: test-e2e
test-e2e: build
	cd web && bun run playwright install --with-deps chromium
	cd web && AMIDA_BINARY="$(CURDIR)/bin/amida" bun run test:e2e
endif
