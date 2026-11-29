# Browser assets and the static host are platform-independent: build them on
# the build platform; only the final Node runtime targets the requested one.
FROM --platform=$BUILDPLATFORM node:26.5.0-bookworm-slim@sha256:2d49d876e96237d76de412761cf05dbfe5aee325cc4406a4d41d5824c5bb8beb AS package-manager

ARG NPM_REGISTRY=https://registry.npmjs.org
ENV PNPM_HOME="/pnpm"
ENV PATH="$PNPM_HOME:$PATH"
RUN npm install --global pnpm@11.7.0 --registry="$NPM_REGISTRY" \
    && npm config set registry "$NPM_REGISTRY" --location=user \
    && npm config set @openai:registry https://registry.npmjs.org --location=user
WORKDIR /app

FROM package-manager AS dependencies
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY patches ./patches
COPY apps/abbot-web/package.json ./apps/abbot-web/package.json
COPY contracts/generated/typescript/package.json ./contracts/generated/typescript/package.json
RUN --mount=type=cache,id=pnpm-store-web-node26.5.0-pnpm11.7.0-linux-amd64,sharing=locked,target=/pnpm/store \
    pnpm install --filter @abbot/web... --frozen-lockfile --trust-lockfile \
    --store-dir /pnpm/store --fetch-retries 5 --fetch-timeout 1800000

FROM dependencies AS build
COPY tsconfig.base.json ./
COPY apps/abbot-web ./apps/abbot-web
COPY contracts/generated/typescript ./contracts/generated/typescript
COPY scripts/ci/build-web-runtime.sh ./scripts/ci/build-web-runtime.sh
ENV NODE_ENV=production
RUN pnpm --filter @abbot/web build:assets \
    && bash scripts/ci/build-web-runtime.sh /app/web-static-host.mjs

FROM node:26.5.0-bookworm-slim@sha256:2d49d876e96237d76de412761cf05dbfe5aee325cc4406a4d41d5824c5bb8beb AS runtime
WORKDIR /app
COPY --from=build /app/apps/abbot-web/dist /app/apps/abbot-web/dist
COPY --from=build /app/web-static-host.mjs /app/apps/abbot-web/static-host.mjs
ENV NODE_ENV=production
ENV PORT=3000
EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD node -e "fetch('http://127.0.0.1:3000/healthz').then((r) => { if (!r.ok) process.exit(1); }).catch(() => process.exit(1))"
CMD ["node", "apps/abbot-web/static-host.mjs"]
