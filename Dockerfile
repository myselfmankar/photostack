# syntax=docker/dockerfile:1
# PhotoStack: one Go binary serves the API and the built React app.
#
# Build speed: package downloads, Go modules, compiled Go packages and npm
# packages live in BuildKit cache mounts, so a code change only redoes the
# compile steps (seconds), never the downloads.

# --- Frontend --------------------------------------------------------------------
FROM node:20-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --prefer-offline --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# --- Go build (also the test image: docker compose run --rm test) -------------------
FROM golang:1.26-bookworm AS build
# libvips: HEIC decoding and WebP thumbnails (cgo).
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    rm -f /etc/apt/apt.conf.d/docker-clean \
    && apt-get update && apt-get install -y --no-install-recommends libvips-dev
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/photostack ./cmd/photostack

# --- Runtime ---------------------------------------------------------------------
FROM debian:bookworm-slim
# Shared by every image, so it stays cached whatever the build args are.
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    rm -f /etc/apt/apt.conf.d/docker-clean \
    && apt-get update && apt-get install -y --no-install-recommends ca-certificates libvips42 \
    && useradd --system --uid 10001 photostack \
    && mkdir -p /data/uploads && chown -R photostack /data

# WITH_POSTGRES=true bundles Postgres for the self-contained demo: with no
# DATABASE_URL, docker/entrypoint.sh starts a throwaway database in the container.
# Its own layer, so switching it doesn't reinstall libvips. No default cluster is
# created at install time; the entrypoint makes its own in /tmp.
ARG WITH_POSTGRES=false
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    if [ "$WITH_POSTGRES" = "true" ]; then \
      mkdir -p /etc/postgresql-common \
      && echo 'create_main_cluster = false' > /etc/postgresql-common/createcluster.conf \
      && apt-get update && apt-get install -y --no-install-recommends postgresql-15; \
    fi

# Least-changing first, so a code change only replaces the last layers.
WORKDIR /app
COPY demo-photos ./demo-photos
COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh
COPY --from=frontend /src/frontend/dist ./web
COPY --from=build /out/photostack /usr/local/bin/photostack

# Everything that changes at runtime lives in /data (mount a volume there).
ENV UPLOADS_DIR=/data/uploads \
    STATIC_DIR=/app/web \
    DEMO_DIR=/app/demo-photos \
    PORT=8000
USER photostack
EXPOSE 8000
CMD ["sh", "/usr/local/bin/entrypoint.sh"]
