# Server image: Go binary plus the built web app. Data lives in /data, which
# must be a persistent volume.

FROM node:24-alpine AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# The commit being built, read straight from .git so no one has to pass it.
# Falls back to "dev" when there is no .git directory (e.g. a worktree, where
# .git is a file).
FROM alpine:3.22 AS rev
COPY .git /git
RUN set -e; sha=dev; \
    if [ -f /git/HEAD ]; then \
      head=$(cat /git/HEAD); \
      case "$head" in \
        "ref: "*) ref=${head#ref: }; \
          sha=$(cat "/git/$ref" 2>/dev/null || grep " $ref\$" /git/packed-refs 2>/dev/null | cut -d' ' -f1) ;; \
        *) sha=$head ;; \
      esac; \
    fi; \
    echo "${sha:-dev}" | cut -c1-8 > /rev

FROM golang:1.26-alpine AS server
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=rev /rev /rev
# VERSION overrides the commit when set.
ARG VERSION=
RUN v="${VERSION:-$(cat /rev)}"; CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/sunset-valley/abbot/server/internal/version.Version=$v" \
    -o /out/bot ./cmd/bot

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata wget \
    && adduser -D -u 10001 bot \
    && mkdir -p /data && chown bot /data
COPY --from=server /out/bot /usr/local/bin/bot
COPY --from=web /src/web/dist /app/web
USER bot
ENV BOT_ADDR=:8091 BOT_DATA_DIR=/data BOT_WEB_DIR=/app/web
EXPOSE 8091
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
    CMD wget -q -O /dev/null http://127.0.0.1:8091/healthz || exit 1
ENTRYPOINT ["bot"]
