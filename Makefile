.PHONY: build web-build install dev test test-go test-web

build: web-build
	go build -o bin/amida ./cmd/amida

install:
	cd web && bun install --frozen-lockfile

web-build: install
	cd web && bun run build

dev: install
	cd web && bun run dev

test: test-go test-web

test-go: build
	AMIDA_BINARY="$(CURDIR)/bin/amida" go test -count=1 ./...

test-web: install
	cd web && bun run test

.PHONY: generate-api check-api

generate-api: install
	go tool oapi-codegen -package api -generate types,chi-server -o internal/api/generated.go api/openapi.yaml
	cd web && bun run orval && bun run prettier --write src/generated

check-api: generate-api
	git diff --exit-code -- internal/api/generated.go web/src/generated
	test -z "$$(git ls-files --others --exclude-standard -- internal/api/generated.go web/src/generated)"
