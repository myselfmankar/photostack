# PhotoStack

A self-hosted photo library. Drop in your photos and PhotoStack reads when and
where they were taken, builds a timeline, groups them into albums, puts them on
a map, and finds duplicates. A small, understandable Google Photos you run yourself.

**[Website](https://myselfmankar.github.io/photostack/) · [Live demo](https://photostack.onrender.com)** (read-only, sample photos)

![PhotoStack timeline](docs/screenshots/timeline.webp)

## Features

- **Timeline**: every photo, grouped by day, keeping its real shape
- **Reads your photos**: date, camera, lens, exposure and GPS from EXIF; iPhone HEIC included
- **Albums**: your own albums, plus automatic month albums
- **Trips**: photos taken close together are grouped into trip albums, named after where they were taken ("Goa · Sep 3 – 5, 2015")
- **On this day**: photos from around today's date in earlier years, at the top of the timeline
- **Map**: photos on a map, with street addresses (OpenStreetMap)
- **Search**: by place, camera, tag or file name
- **Duplicates**: exact copies are refused at upload (SHA-256); resized or re-saved copies are grouped (dHash)
- **Integrity checks**: real file type, signs of editing, data hidden after the image
- **Library health**: what needs fixing, with a retry button
- **Optional AI tags** with a Gemini key

Photos only (JPG, PNG, HEIC). Videos are left out on purpose to keep the scope small.

## Run it

PhotoStack runs in Docker. You need [Docker](https://docs.docker.com/get-docker/) and nothing else.

```bash
docker compose up --build
```

Open http://localhost:8000. Photos live in the `uploads` volume, the database in `pgdata`.

To try it with the sample photos in `demo-photos/` (read-only):

```bash
DEMO_MODE=true docker compose up --build
```

### Settings

Set these in a `.env` file next to `docker-compose.yml` (see `.env.example`). All are optional.

| Variable | Default | What it does |
|---|---|---|
| `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB` | `photostack` | Database credentials |
| `GEOCODING_ENABLED` | `true` | Look up street addresses for GPS positions |
| `GEMINI_API_KEY` | unset | Turns on AI tagging. Sends 400px thumbnails to Google |
| `DEMO_MODE` | `false` | Read-only demo seeded from `demo-photos/` |

## How it works

A Go server (standard library `net/http`) serves the JSON API, the photos and the
React app from one container, with Postgres next to it. Uploads return
immediately; a pool of goroutines reads EXIF, makes WebP thumbnails with libvips,
fingerprints the image, and then (optionally) geocodes and tags it.

```
cmd/photostack/   entry point: config → database → indexer → HTTP server
internal/         api, store (SQL), indexer, media, thumbnail, storage, ...
migrations/       SQL schema, applied at startup
frontend/         React + TypeScript + Tailwind
demo-photos/      sample library for the demo and for trying things out
```

See **[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)** for the data model, the
upload flow and the design decisions.

## Development

Everything runs in containers:

```bash
docker compose run --rm test          # Go tests against a throwaway Postgres (source is mounted: no rebuild)
docker compose up --build             # the app
```

The frontend can run on its own with hot reload (`npm --prefix frontend run dev`);
it proxies `/api` and `/uploads` to the app on port 8000.

## CI/CD

- **CI** (every pull request and push to `main`): `go vet`, golangci-lint, Go tests
  against Postgres, frontend typecheck and build, Docker build.
- **Release** (push to `main` or a `v*` tag): publishes the image to
  `ghcr.io/myselfmankar/photostack`.
- **Demo**: Render deploys `main` from `render.yaml`. The demo image bundles its own
  throwaway Postgres (`WITH_POSTGRES=true`), so it needs no external database:

  ```bash
  docker build --build-arg WITH_POSTGRES=true -t photostack-demo .
  docker run --rm -e DEMO_MODE=true -p 8000:8000 photostack-demo
  ```

## License

MIT
