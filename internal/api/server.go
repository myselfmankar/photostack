// Package api serves the JSON API under /api/v1, the uploads folder under
// /uploads, and the built React app for every other path.
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/myselfmankar/photostack/internal/indexer"
	"github.com/myselfmankar/photostack/internal/storage"
	"github.com/myselfmankar/photostack/internal/store"
)

// Config wires the server to its dependencies.
type Config struct {
	Store     *store.Store
	Files     *storage.Storage
	Indexer   *indexer.Indexer
	DemoMode  bool
	StaticDir string // built React app; skipped when it doesn't exist
	Log       *slog.Logger
}

type server struct {
	Config
}

// New returns the HTTP handler for the whole app.
func New(cfg Config) http.Handler {
	s := &server{cfg}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/config", s.getConfig)

	mux.HandleFunc("POST /api/v1/images", s.uploadImage)
	mux.HandleFunc("GET /api/v1/images", s.listImages)
	mux.HandleFunc("GET /api/v1/images/{id}", s.getImage)
	mux.HandleFunc("POST /api/v1/images/{id}/favorite", s.toggleFavorite)
	mux.HandleFunc("DELETE /api/v1/images/{id}", s.deleteImage)
	mux.HandleFunc("POST /api/v1/batch/images/delete", s.batchDelete)
	mux.HandleFunc("POST /api/v1/batch/images/favorite", s.batchFavorite)

	mux.HandleFunc("GET /api/v1/albums/months", s.listMonths)
	mux.HandleFunc("GET /api/v1/albums/months/{year}/{month}", s.monthImages)
	mux.HandleFunc("GET /api/v1/albums", s.listAlbums)
	mux.HandleFunc("POST /api/v1/albums", s.createAlbum)
	mux.HandleFunc("GET /api/v1/albums/{id}", s.getAlbum)
	mux.HandleFunc("PATCH /api/v1/albums/{id}", s.updateAlbum)
	mux.HandleFunc("DELETE /api/v1/albums/{id}", s.deleteAlbum)
	mux.HandleFunc("POST /api/v1/albums/{id}/images", s.addToAlbum)
	mux.HandleFunc("POST /api/v1/albums/{id}/images/remove", s.removeFromAlbum)

	mux.HandleFunc("GET /api/v1/memories", s.memories)
	mux.HandleFunc("GET /api/v1/trips", s.listTrips)
	mux.HandleFunc("GET /api/v1/trips/{id}", s.getTrip)

	mux.HandleFunc("GET /api/v1/search", s.search)
	mux.HandleFunc("GET /api/v1/map/data", s.mapData)
	mux.HandleFunc("GET /api/v1/filters/cameras", s.listCameras)
	mux.HandleFunc("GET /api/v1/filters/locations", s.listLocations)
	mux.HandleFunc("GET /api/v1/filters/dates", s.listDates)
	mux.HandleFunc("GET /api/v1/duplicates", s.duplicates)
	mux.HandleFunc("GET /api/v1/library", s.libraryHealth)
	mux.HandleFunc("POST /api/v1/library/reindex", s.reindex)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "Not Found")
	})
	mux.Handle("GET /uploads/", http.StripPrefix(storage.URLPrefix, noListing(http.FileServer(http.Dir(s.Files.Root)))))
	if info, err := os.Stat(s.StaticDir); err == nil && info.IsDir() {
		mux.HandleFunc("/", s.frontend) // no method: "GET /" would conflict with "/api/"
	}

	return s.logRequests(s.demoGuard(mux))
}

func (s *server) getConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"demo_mode": s.DemoMode})
}

// demoGuard makes the public demo read-only: any API request that would change data is refused.
func (s *server) demoGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.DemoMode && strings.HasPrefix(r.URL.Path, "/api/") &&
			r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			writeError(w, http.StatusForbidden, "This is a read-only demo.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.Log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration", time.Since(start).Round(time.Millisecond))
	})
}

// noListing hides directory listings of the uploads folder.
func noListing(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// frontend serves a file of the built React app, or index.html so client-side routes work.
func (s *server) frontend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	name := filepath.Join(s.StaticDir, filepath.FromSlash(path.Clean("/"+r.URL.Path)))
	if info, err := os.Stat(name); err == nil && !info.IsDir() {
		http.ServeFile(w, r, name)
		return
	}
	http.ServeFile(w, r, filepath.Join(s.StaticDir, "index.html"))
}

// --- helpers --------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError sends {"detail": msg}, the shape the frontend reads errors from.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"detail": msg})
}

// serverError logs an unexpected error and sends a 500.
func (s *server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "Internal server error")
}

// fail sends 404 for store.ErrNotFound and 500 for anything else.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error, notFoundMsg string) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, notFoundMsg)
		return
	}
	s.serverError(w, r, err)
}

// pathID parses a numeric path value such as {id}.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, name+" must be an integer")
		return 0, false
	}
	return id, true
}

// decodeJSON reads a JSON request body into v (at most 1 MB).
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "Invalid request body: "+err.Error())
		return false
	}
	return true
}

// queryInt reads an integer query parameter, or def when it's absent.
func queryInt(w http.ResponseWriter, r *http.Request, name string, def int) (int, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		writeError(w, http.StatusUnprocessableEntity, name+" must be a non-negative integer")
		return 0, false
	}
	return n, true
}
