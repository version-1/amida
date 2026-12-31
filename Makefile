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
