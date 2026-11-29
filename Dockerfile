# Server image: Go binary plus the built web app. Data lives in /data, which
# must be a persistent volume.

FROM node:24-alpine AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM golang:1.26-alpine AS server
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/sunset-valley/abbot/server/internal/version.Version=${VERSION}" \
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
