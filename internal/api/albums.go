package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/myselfmankar/photostack/internal/store"
)

// Albums come in two kinds:
//   - months: automatic, one per month that has photos (by date taken), read-only
//   - custom albums: made by the user; deleting one never deletes its photos

func (s *server) listMonths(w http.ResponseWriter, r *http.Request) {
	months, err := s.Store.Months(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, months)
}

func (s *server) monthImages(w http.ResponseWriter, r *http.Request) {
	year, ok := pathID(w, r, "year")
	if !ok {
		return
	}
	month, ok := pathID(w, r, "month")
	if !ok {
		return
	}
	images, err := s.Store.MonthImages(r.Context(), int(year), int(month))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, images)
}

func (s *server) listAlbums(w http.ResponseWriter, r *http.Request) {
	albums, err := s.Store.Albums(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, albums)
}

// albumName trims a name and checks it's 1-100 characters.
func albumName(w http.ResponseWriter, raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
		writeError(w, http.StatusUnprocessableEntity, "Album name must be 1-100 characters")
		return "", false
	}
	return name, true
}

func (s *server) createAlbum(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	name, ok := albumName(w, body.Name)
	if !ok {
		return
	}
	album, err := s.Store.CreateAlbum(r.Context(), name, body.Description)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, album)
}

func (s *server) getAlbum(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	album, err := s.Store.Album(r.Context(), id)
	if err != nil {
		s.fail(w, r, err, "Album not found")
		return
	}
	writeJSON(w, http.StatusOK, album)
}

// updateAlbum is a PATCH: only the fields that are sent change.
func (s *server) updateAlbum(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body map[string]json.RawMessage
	if !decodeJSON(w, r, &body) {
		return
	}
	var changes store.AlbumChanges
	if raw, sent := body["name"]; sent && string(raw) != "null" {
		var name string
		if err := json.Unmarshal(raw, &name); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "name must be a string")
			return
		}
		if name, ok = albumName(w, name); !ok {
			return
		}
		changes.Name = &name
	}
	if raw, sent := body["description"]; sent {
		if err := json.Unmarshal(raw, &changes.Description); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "description must be a string or null")
			return
		}
		changes.SetDescription = true
	}

	album, err := s.Store.UpdateAlbum(r.Context(), id, changes)
	if err != nil {
		s.fail(w, r, err, "Album not found")
		return
	}
	writeJSON(w, http.StatusOK, album)
}

func (s *server) deleteAlbum(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.Store.DeleteAlbum(r.Context(), id); err != nil {
		s.fail(w, r, err, "Album not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) addToAlbum(w http.ResponseWriter, r *http.Request) {
	s.changeAlbum(w, r, s.Store.AddToAlbum)
}

// removeFromAlbum is POST, not DELETE: it takes a list of ids in the body.
func (s *server) removeFromAlbum(w http.ResponseWriter, r *http.Request) {
	s.changeAlbum(w, r, s.Store.RemoveFromAlbum)
}

// changeAlbum applies change to the album's photos and returns the updated album.
func (s *server) changeAlbum(w http.ResponseWriter, r *http.Request,
	change func(ctx context.Context, albumID int64, imageIDs []int64) error) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var ids []int64
	if !decodeJSON(w, r, &ids) {
		return
	}
	ctx := r.Context()
	if _, err := s.Store.Album(ctx, id); err != nil {
		s.fail(w, r, err, "Album not found")
		return
	}
	if err := change(ctx, id, ids); err != nil {
		s.serverError(w, r, err)
		return
	}
	album, err := s.Store.Album(ctx, id)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, album)
}
