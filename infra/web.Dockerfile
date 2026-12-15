ARG NODE_IMAGE=node:24.23.0-bookworm-slim
ARG CADDY_IMAGE=caddy:2.11.7-alpine
FROM ${NODE_IMAGE} AS sources
WORKDIR /src
RUN npm install --global pnpm@11.9.0
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY apps/web/package.json apps/web/
COPY packages/api-client/package.json packages/api-client/
RUN pnpm --filter @yanmingtong/web... install --frozen-lockfile
COPY packages/api-client/src packages/api-client/src
COPY backend/cmd/import-data/web/admin.js \
     backend/cmd/import-data/web/admin.d.ts \
     backend/cmd/import-data/web/rules.js \
     backend/cmd/import-data/web/style.css \
     backend/cmd/import-data/web/admin.css \
     backend/cmd/import-data/web/
COPY apps/web/index.html apps/web/tsconfig.json apps/web/vite.config.ts apps/web/
COPY apps/web/public apps/web/public
COPY apps/web/src apps/web/src

FROM sources AS workspace-build
RUN pnpm build:web:workspace

FROM sources AS release-build
RUN pnpm build:web

FROM ${CADDY_IMAGE} AS gateway
COPY infra/web.routes.caddy /etc/caddy/web.routes.caddy

FROM gateway AS local-http
COPY --from=workspace-build /src/apps/web/dist-workspace-preview /srv/web
COPY infra/Caddyfile.local-http /etc/caddy/Caddyfile

# The default image remains the release bundle, not the workspace preview.
FROM gateway AS release
COPY --from=release-build /src/apps/web/dist /srv/web
COPY infra/Caddyfile /etc/caddy/Caddyfile
