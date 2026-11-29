# Only v* tags count; tags left from the previous codebase are ignored.
VERSION ?= $(shell git describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/sunset-valley/abbot/server/internal/version.Version=$(VERSION)

.PHONY: dev dev-server dev-web build test check web-deps

# Runs the Go server on :8091 and Vite on :5173 (open http://localhost:5173).
# Vite proxies /api and /healthz to the server.
dev: web-deps
	@$(MAKE) -j2 dev-server dev-web

dev-server:
	cd server && BOT_DATA_DIR=../data go run ./cmd/bot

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
