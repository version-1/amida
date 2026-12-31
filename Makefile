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

.PHONY: generate-projects
generate-projects: install
	go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.5.1 -package projectapi -generate types,chi-server -o internal/api/projectapi/generated.go api/openapi.yaml
	cd web && bun run orval --config orval.projects.ts && bun run prettier --write src/generated/project*.ts
