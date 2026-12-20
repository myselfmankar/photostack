# PhotoStack: one Go binary serves the API and the built React app.

# --- Frontend --------------------------------------------------------------------
FROM node:20-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# --- Go build (also the test image: docker compose run --rm test) -------------------
FROM golang:1.26-bookworm AS build
# libvips: HEIC decoding and WebP thumbnails (cgo). ffmpeg: video thumbnails in tests.
RUN apt-get update \
    && apt-get install -y --no-install-recommends libvips-dev ffmpeg \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN go build -trimpath -ldflags="-s -w" -o /out/photostack ./cmd/photostack

# --- Runtime ---------------------------------------------------------------------
FROM debian:bookworm-slim
# ffmpeg gives videos thumbnails, duration, date and GPS (~80 MB).
# Build with --build-arg WITH_FFMPEG=false to leave it out; videos still play.
ARG WITH_FFMPEG=true
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libvips42 \
       $(if [ "$WITH_FFMPEG" = "true" ]; then echo ffmpeg; fi) \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 photostack \
    && mkdir -p /data/uploads && chown -R photostack /data

WORKDIR /app
COPY --from=build /out/photostack /usr/local/bin/photostack
COPY --from=frontend /src/frontend/dist ./web
COPY demo-photos ./demo-photos

# Everything that changes at runtime lives in /data (mount a volume there).
ENV UPLOADS_DIR=/data/uploads \
    STATIC_DIR=/app/web \
    DEMO_DIR=/app/demo-photos \
    PORT=8000
USER photostack
EXPOSE 8000
CMD ["photostack"]
