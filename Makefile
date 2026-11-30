# Only v* tags count; tags left from the previous codebase are ignored.
VERSION ?= $(shell git describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/sunset-valley/abbot/server/internal/version.Version=$(VERSION)

.PHONY: dev dev-server dev-web dev-botd dev-botd-pair build test check web-deps

# Runs the Go server on :8091 and Vite on :5173 (open http://localhost:5173).
# Vite proxies /api and /healthz to the server.
dev: web-deps
	@$(MAKE) -j2 dev-server dev-web

# The owner password for local development; set BOT_OWNER_PASSWORD to override.
BOT_OWNER_PASSWORD ?= dev

# Variables in .env and then .env.local at the repository root (both
# gitignored; see .env.example) are loaded first, so local secrets such as the
# Google OAuth client live there. .env.local overrides .env.
dev-server:
	cd server && set -a && { [ ! -f ../.env ] || . ../.env; } && \
		{ [ ! -f ../.env.local ] || . ../.env.local; } && set +a && \
		BOT_DATA_DIR=../data BOT_OWNER_PASSWORD=$(BOT_OWNER_PASSWORD) go run ./cmd/bot

# Runs a botd paired with the dev server, keeping its state in data/botd.
# Pair it once: make dev-botd-pair CODE=<code from Settings>.
# It runs a built bin/botd, not `go run`: agents start botd itself as their
# MCP servers (bot tools, browser), and a `go run` binary has no lasting path.
dev-botd:
	cd server && go build -o ../bin/botd ./cmd/botd
	BOTD_HOME=$(CURDIR)/data/botd bin/botd run

dev-botd-pair:
	cd server && BOTD_HOME=../data/botd go run ./cmd/botd pair http://localhost:8091 $(CODE) --name dev

dev-web:
	cd web && pnpm dev

web-deps: web/node_modules/.modules.yaml

web/node_modules/.modules.yaml: web/package.json web/pnpm-lock.yaml
	cd web && pnpm install --frozen-lockfile

# Produces bin/bot, bin/botd and web/dist. Run the server with
# BOT_WEB_DIR=web/dist to serve the app from it.
build: web-deps
	cd web && pnpm build
	cd server && go build -ldflags "$(LDFLAGS)" -o ../bin/bot ./cmd/bot
	cd server && go build -ldflags "$(LDFLAGS)" -o ../bin/botd ./cmd/botd

test: web-deps
	cd server && go test ./...
	cd web && pnpm test

# Format, lint and unit tests for both sides; CI runs exactly this.
check: web-deps
	cd server && test -z "$$(gofmt -l .)" || (gofmt -l . && echo "run gofmt -w server" && false)
	cd server && go vet ./...
	cd server && go test ./...
	cd web && pnpm format:check
	cd web && pnpm typecheck
	cd web && pnpm test
