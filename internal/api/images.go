package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/myselfmankar/photostack/internal/integrity"
	"github.com/myselfmankar/photostack/internal/media"
	"github.com/myselfmankar/photostack/internal/storage"
	"github.com/myselfmankar/photostack/internal/store"
)

const maxUploadBytes = 4 << 30 // 4 GiB, enough for long phone videos

// headWriter keeps the first len(buf) bytes written to it, for file-type sniffing.
type headWriter struct {
	buf []byte
	n   int
}

func (h *headWriter) Write(p []byte) (int, error) {
	h.n += copy(h.buf[h.n:], p)
	return len(p), nil
}

// uploadImage saves the file, creates a "processing" row, and indexes it in the background.
func (s *server) uploadImage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "Expected a multipart form with a 'file' field")
		return
	}
	defer file.Close() //nolint:errcheck // read-only

	name, ok := storage.SafeFilename(header.Filename)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid file name")
		return
	}
	if !storage.IsSupported(name) {
		writeError(w, http.StatusBadRequest, "Unsupported file type")
		return
	}

	// Stream to a temp file in the uploads folder while hashing, so videos never sit in memory.
	tmp, err := os.CreateTemp(s.Files.Root, ".upload-*")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // gone already after a successful rename
	hash := sha256.New()
	head := &headWriter{buf: make([]byte, 16)}
	_, err = io.Copy(io.MultiWriter(tmp, hash, head), file)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	actual := integrity.RealType(head.buf[:head.n])
	if actual == "" || actual != integrity.ExtensionType(name) {
		writeError(w, http.StatusBadRequest, "The file's contents don't match its extension")
		return
	}

	ctx := r.Context()
	digest := hex.EncodeToString(hash.Sum(nil))
	same, err := s.Store.ImageBySHA256(ctx, digest)
	switch {
	case err == nil && same.Filename == name:
		writeJSON(w, http.StatusCreated, same) // re-uploading the same file is a no-op
		return
	case err == nil:
		writeError(w, http.StatusConflict, "This exact file is already in the library as "+same.Filename)
		return
	case !errors.Is(err, store.ErrNotFound):
		s.serverError(w, r, err)
		return
	}

	// A different file with a name we already have (IMG_0001.jpg from two phones):
	// keep both. Only a failed or unfinished row with this name is retried in place.
	if existing, err := s.Store.ImageByFilename(ctx, name); err == nil && existing.Status == "completed" {
		name = storage.UniqueFilename(name, func(n string) bool {
			taken, err := s.Store.FilenameTaken(ctx, n)
			return s.Files.Exists(n) || taken || err != nil
		})
	}

	if err := os.Rename(tmp.Name(), s.Files.OriginalPath(name)); err != nil {
		s.serverError(w, r, err)
		return
	}
	id, err := s.Indexer.Queue(ctx, name)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	img, err := s.Store.ImageByID(ctx, id)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, img)
}

func (s *server) listImages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.ImageFilter{
		SortBy:   q.Get("sort_by"),
		Camera:   q.Get("camera_model"),
		Location: q.Get("location"),
		Status:   q.Get("status"),
		Issue:    q.Get("issue"),
	}
	var ok bool
	if f.Skip, ok = queryInt(w, r, "skip", 0); !ok {
		return
	}
	if f.Limit, ok = queryInt(w, r, "limit", 20); !ok {
		return
	}
	if date := q.Get("date"); date != "" { // "YYYY-MM"; anything else is ignored
		if _, err := fmt.Sscanf(date, "%d-%d", &f.Year, &f.Month); err != nil {
			f.Year, f.Month = 0, 0
		}
	}
	if raw := q.Get("is_favorite"); raw != "" {
		fav, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "is_favorite must be true or false")
			return
		}
		f.Favorite = &fav
	}

	images, err := s.Store.ListImages(r.Context(), f)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, images)
}

func (s *server) getImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	img, err := s.Store.ImageByID(r.Context(), id)
	if err != nil {
		s.fail(w, r, err, "Image not found")
		return
	}
	writeJSON(w, http.StatusOK, img)
}

func (s *server) toggleFavorite(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	images, err := s.Store.ToggleFavorites(r.Context(), []int64{id})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if len(images) == 0 {
		writeError(w, http.StatusNotFound, "Image not found")
		return
	}
	writeJSON(w, http.StatusOK, images[0])
}

func (s *server) deleteImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if s.deleteImages(w, r, []int64{id}, "Image not found") {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *server) batchDelete(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	if !decodeJSON(w, r, &ids) {
		return
	}
	if s.deleteImages(w, r, ids, "No images found for deletion") {
		w.WriteHeader(http.StatusNoContent)
	}
}

// deleteImages deletes rows and files; it writes an error and returns false if none existed.
func (s *server) deleteImages(w http.ResponseWriter, r *http.Request, ids []int64, notFoundMsg string) bool {
	names, err := s.Store.DeleteImages(r.Context(), ids)
	if err != nil {
		s.serverError(w, r, err)
		return false
	}
	if len(names) == 0 {
		writeError(w, http.StatusNotFound, notFoundMsg)
		return false
	}
	for _, name := range names {
		if err := s.Files.Delete(name); err != nil {
			s.Log.Warn("delete files", "file", name, "err", err)
		}
	}
	return true
}

func (s *server) batchFavorite(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	if !decodeJSON(w, r, &ids) {
		return
	}
	images, err := s.Store.ToggleFavorites(r.Context(), ids)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if len(images) == 0 {
		writeError(w, http.StatusNotFound, "No images found for status toggle")
		return
	}
	writeJSON(w, http.StatusOK, images)
}

func (s *server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if !r.URL.Query().Has("q") {
		writeError(w, http.StatusUnprocessableEntity, "q is required")
		return
	}
	images, err := s.Store.Search(r.Context(), q, 100)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, images)
}

func (s *server) duplicates(w http.ResponseWriter, r *http.Request) {
	groups, err := s.Store.Duplicates(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

func (s *server) libraryHealth(w http.ResponseWriter, r *http.Request) {
	health, err := s.Store.LibraryHealth(r.Context(), s.Files.DerivedSize())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, health)
}

// reindex indexes the files with an issue again, in the background.
func (s *server) reindex(w http.ResponseWriter, r *http.Request) {
	issue := r.URL.Query().Get("issue")
	if issue != "failed" && issue != "video_no_thumbnail" {
		writeError(w, http.StatusUnprocessableEntity, "issue must be 'failed' or 'video_no_thumbnail'")
		return
	}
	if issue == "video_no_thumbnail" && !media.FFmpegAvailable() {
		writeError(w, http.StatusConflict, "Install ffmpeg on the server first")
		return
	}
	ids, err := s.Store.IDsWithIssue(r.Context(), issue)
	if err == nil && len(ids) > 0 {
		err = s.Indexer.Reindex(r.Context(), ids)
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]int{"queued": len(ids)})
}
