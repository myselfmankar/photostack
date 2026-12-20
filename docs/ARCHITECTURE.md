# PhotoStack architecture

PhotoStack is a self-hosted photo library: drop photos in, and it indexes them
(dates, camera, GPS, thumbnails), groups them into albums, puts them on a map,
finds duplicates, and lets you search. One Go binary serves the API, the photos
and the built React app; Postgres runs next to it. Both run in Docker.

```
Browser (React SPA)
   │  JSON over /api/v1/...        images over /uploads/...
   ▼
Go server (cmd/photostack)
   ├── internal/api        HTTP handlers (net/http): validate input, call store, write JSON
   ├── internal/store      every SQL query (pgx, no ORM)
   ├── internal/indexer    worker goroutines: file -> database row; geocoder goroutine
   ├── internal/media      EXIF, GPS, dHash fingerprint
   ├── internal/thumbnail  WebP thumbnails and HEIC previews (libvips via govips, cgo)
   ├── internal/integrity  file type, SHA-256, hidden data, editing software
   ├── internal/storage    the only code that knows the uploads/ folder layout
   └── internal/geocode, internal/tagger   optional outside calls (Nominatim, Gemini)
   ▼
Postgres (migrations/ applied at startup)     uploads/ folder on disk
```

## Data model

```mermaid
erDiagram
    IMAGE ||--o{ IMAGE_TAGS : has
    TAG ||--o{ IMAGE_TAGS : labels
    ALBUM ||--o{ ALBUM_IMAGES : contains
    IMAGE ||--o{ ALBUM_IMAGES : "is in"
    IMAGE {
        int id
        string filename "unique; file is uploads/<filename>"
        string status "processing | completed | failed"
        bool is_favorite
        int width
        int height
        datetime date_taken "from EXIF"
        string camera_model "plus lens, aperture, shutter, ISO"
        float latitude "from EXIF GPS"
        float longitude
        string address "looked up later"
        string fingerprint "dHash, for near-duplicates"
        string sha256 "exact duplicates"
    }
    ALBUM {
        int id
        string name
        datetime created_at
    }
    TAG {
        int id
        string name
    }
```

Everything about one photo is one row: each photo has exactly one set of EXIF
data and one location, so separate tables would only add joins. Tags and albums
are many-to-many, so they get join tables. **Month albums are not stored**: they
are a query grouping photos by `date_taken`.

## What happens when a photo arrives

```mermaid
sequenceDiagram
    participant U as Browser
    participant R as POST /api/v1/images
    participant I as indexer (goroutine)
    participant D as Database
    U->>R: upload file
    R->>R: check real file type matches extension, reject exact copies (SHA-256)
    R->>D: insert row, status = processing
    R-->>U: 201 (returns immediately)
    I->>I: readPhoto(): size, EXIF, GPS, fingerprint, SHA-256
    I->>I: thumbnail.FromFile(): 400px WebP thumbnail (+ 1920px preview for HEIC)
    I->>D: save fields, status = completed
    I->>D: geocode GPS -> street address (optional, needs internet)
    I->>D: AI tags (optional, needs GEMINI_API_KEY)
```

Steps after "save" can fail without losing the photo. At startup the same
indexer scans `uploads/` for files added directly to the folder, or that
failed before.

## Design decisions

| Decision | Why |
|---|---|
| **Postgres only, in Docker** | One supported setup: `docker compose up` starts the app and the database together. |
| **Plain SQL with pgx, no ORM** | About 30 queries over 5 tables, and the interesting ones (search, duplicate groups, month albums, library-health counts) are SQL an ORM would only hide. Queries are explicit `Scan` calls in `internal/store`; filters are built from fixed SQL fragments with `$n` parameters. |
| **goose migrations, embedded** | The schema is versioned SQL in `migrations/`, compiled into the binary and applied at startup. |
| **Goroutine worker pool**, not a job queue | Indexing one photo takes well under a second. A buffered channel feeds a few workers; unfinished rows are picked up again by the startup scan, so nothing is lost on restart. |
| **Geocoding in its own goroutine** | Nominatim allows one request per second, so a single goroutine works through photos missing an address, woken whenever a photo with GPS is saved. |
| **libvips for images** | Go's standard library can't decode HEIC or encode WebP. libvips does both, fast and with little memory; it needs cgo, which is fine because the app is built and run in Docker. |
| **Two kinds of duplicate check** | SHA-256 of the bytes refuses exact copies at upload. A 64-bit dHash (9×8 grayscale, compare neighbours) groups resized or re-saved copies. |
| **Trips are computed, not stored** | A trip is a run of dated photos with no gap over 48 hours, at least 3 photos, and a known place; it's named after its most-photographed cities (city and country come from the same Nominatim lookup as the address). Recomputing on each request costs one indexed query, and trips can never go stale when photos are added or deleted. A trip's id is its first photo's id. |
| **On this day** | Photos within 3 days of today's month and day in earlier years, grouped by year. The browser sends its local date, so "today" matches the user's time zone. |
| **Photos only, no video** | Left out on purpose to keep the scope small: video needs ffmpeg in the image (~80 MB), a player, and format fallbacks. Uploads of other types get 400. |
| **AI only as an optional plugin** | The tagger is off without an API key, sends just the thumbnail, and runs after the photo is saved. |
| **Interfaces where they're consumed** | The indexer defines small `Geocoder` and `Tagger` interfaces; they stay nil when a feature is off, and tests can swap them. |
| **Same API as before** | The React app was kept unchanged: routes and JSON shapes match the previous Python backend. |

## Running checks

```bash
docker compose run --rm test   # go test ./... against a throwaway Postgres
```

CI (`.github/workflows/ci.yml`) also runs `go vet`, golangci-lint, the frontend
typecheck and build, and a Docker build. `release.yml` publishes the image to GHCR.
