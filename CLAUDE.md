# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

PhotoStack is a self-hosted photo library (photos only: JPG, PNG, HEIC; video is deliberately out of scope): a Go backend (`cmd/`, `internal/`) serving a React/TypeScript/Tailwind SPA (`frontend/`), with Postgres. It runs only in Docker. `docs/ARCHITECTURE.md` has the data model, upload flow and design decisions.

## Commands

```bash
docker compose up --build                     # app on :8000 + Postgres
DEMO_MODE=true docker compose up --build      # read-only, seeded from demo-photos/
docker compose run --rm test                  # go test ./... against a throwaway Postgres (testdb); source is mounted, no rebuild
docker compose run --rm test go test ./internal/api -run TestAlbumsAndMonths -v   # single test

go test ./internal/storage ./internal/integrity ./internal/media ./internal/tagger  # pure-Go packages run on the host too
npm --prefix frontend run typecheck
npm --prefix frontend run dev                 # Vite; proxies /api and /uploads to :8000
```

`internal/thumbnail` uses libvips through cgo (govips), so anything importing it (`api`, `indexer`, `cmd`) only builds where `libvips-dev` is installed: the Dockerfile's `build` stage, or CI. DB tests use `TEST_DATABASE_URL` and skip without it; `testutil.Database` drops and re-migrates the `public` schema, so never point it at a real database.

## Architecture

- **One binary**: `cmd/photostack/main.go` wires config → pgx pool + goose migrations (`migrations/*.sql`, embedded) → storage → indexer → `api.New` handler. The API is under `/api/v1`, uploads are served at `/uploads`, and every other path serves `STATIC_DIR` (built React app) with an `index.html` fallback.
- **No ORM**: all SQL lives in `internal/store` (pgx, explicit `Scan` via `scanImage`/`imageColumns`). Image lists go through `queryImages`, which also loads tags and albums in two batched queries. Dynamic filters use the small `where` builder with `?` → `$n`. Library-health issues are SQL fragments in `store.Issues`, shared by counts and the `?issue=` filter.
- **Indexing**: upload streams to a temp file while hashing (SHA-256 rejects exact duplicates), then `indexer.Queue` creates a `processing` row and sends a job down a channel to worker goroutines. A worker runs `media` (EXIF/GPS, dHash), `thumbnail` (WebP thumbnail, plus a preview for HEIC) and `store.SaveIndexResult`, then optional tagging. A separate goroutine geocodes rows missing an address, one request per second. The startup `Scan` re-queues any file in `uploads/` that isn't `completed`.
- **`internal/storage` is the only code that knows the uploads layout**; get paths and URLs from it.
- **The API contract is fixed by the frontend**: JSON field names, `{"detail": "..."}` errors, and timestamps without a zone (`store.Time`, `2006-01-02T15:04:05.999999`). `frontend/src/lib/api.ts` and `src/types/index.ts` are the consumers; keep them in sync.
- **Trips and memories** (`store/memories.go`) are computed per request, never stored: `GroupTrips` is a pure function over dated photos (unit-tested without a DB), names come from the `city`/`country` columns that geocoding fills. Month albums work the same way.
- **Demo mode**: built with `--build-arg WITH_POSTGRES=true`, the image bundles Postgres and `docker/entrypoint.sh` starts a throwaway one when `DATABASE_URL` is unset (how `render.yaml` deploys it). Middleware rejects every non-GET `/api/` request; `internal/demo` copies `demo-photos/` into uploads and seeds albums from `demo-photos/albums.json`.
- **Optional features are nil interfaces**: `indexer.Geocoder` and `indexer.Tagger` stay nil when off. Pass an untyped nil, not a nil pointer.

## CI/CD

`.github/workflows/ci.yml` runs vet, golangci-lint, tests (Postgres service + libvips), the frontend build and a Docker build. `release.yml` pushes the image to GHCR on `main` and `v*` tags. Render deploys `main` via `render.yaml`. `docs/index.html` is the GitHub Pages site.
