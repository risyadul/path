# Build context: web/dashboard (set in docker-compose.yml). The Caddyfile is
# mounted at runtime so routing changes do not need an image rebuild.
FROM node:24.22.3-alpine3.24 AS dashboard
WORKDIR /src
ENV CI=1 COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY . .
RUN pnpm build

FROM caddy:2.11.9-alpine
COPY --from=dashboard --chown=0:0 /src/dist /srv/dashboard
