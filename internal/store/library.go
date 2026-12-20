package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/myselfmankar/photostack/internal/storage"
)

// MapPoint is a geotagged photo on the map.
type MapPoint struct {
	ID           int64   `json:"id"`
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	Address      *string `json:"address"`
	ThumbnailURL string  `json:"thumbnail_url"`
	Filename     string  `json:"filename"`
}

// MapPoints lists every photo with a GPS position.
func (s *Store) MapPoints(ctx context.Context) ([]MapPoint, error) {
	rows, err := s.db.Query(ctx, `SELECT id, latitude, longitude, address, filename FROM images
		WHERE latitude IS NOT NULL AND longitude IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	points := []MapPoint{}
	var p MapPoint
	_, err = forEachRow(rows, []any{&p.ID, &p.Latitude, &p.Longitude, &p.Address, &p.Filename}, func() {
		p.ThumbnailURL = storage.ThumbnailURL(p.Filename)
		points = append(points, p)
	})
	return points, err
}

// Cameras lists distinct camera models, for filtering.
func (s *Store) Cameras(ctx context.Context) ([]string, error) {
	return s.strings(ctx, "SELECT DISTINCT camera_model FROM images WHERE camera_model IS NOT NULL ORDER BY 1")
}

// Locations lists distinct addresses, for filtering.
func (s *Store) Locations(ctx context.Context) ([]string, error) {
	return s.strings(ctx, "SELECT DISTINCT address FROM images WHERE address IS NOT NULL ORDER BY 1")
}

// Dates lists months that have photos, as "YYYY-MM", newest first.
func (s *Store) Dates(ctx context.Context) ([]string, error) {
	return s.strings(ctx, `SELECT DISTINCT to_char(date_taken, 'YYYY-MM') FROM images
		WHERE date_taken IS NOT NULL ORDER BY 1 DESC`)
}

func (s *Store) strings(ctx context.Context, sql string) ([]string, error) {
	rows, err := s.db.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	out := []string{}
	var v string
	_, err = forEachRow(rows, []any{&v}, func() { out = append(out, v) })
	return out, err
}

// Duplicates returns groups of 2+ completed images with the same visual fingerprint, oldest first.
func (s *Store) Duplicates(ctx context.Context) ([][]Image, error) {
	images, err := s.queryImages(ctx, `
		WHERE status = 'completed' AND fingerprint IN (
			SELECT fingerprint FROM images WHERE status = 'completed' AND fingerprint IS NOT NULL
			GROUP BY fingerprint HAVING count(*) > 1)
		ORDER BY fingerprint, upload_date, id`)
	if err != nil {
		return nil, err
	}
	groups := [][]Image{}
	for i, img := range images {
		if i == 0 || *img.Fingerprint != *images[i-1].Fingerprint {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], img)
	}
	return groups, nil
}

// Health summarises the library: counts, storage, and what needs attention.
type Health struct {
	Photos  int `json:"photos"`
	Videos  int `json:"videos"`
	Storage struct {
		Originals  int64 `json:"originals"`
		Thumbnails int64 `json:"thumbnails"`
	} `json:"storage"`
	Issues     map[string]int `json:"issues"`
	Duplicates struct {
		Groups      int   `json:"groups"`
		Copies      int   `json:"copies"`
		WastedBytes int64 `json:"wasted_bytes"`
	} `json:"duplicates"`
	Cameras []NameValue `json:"cameras"`
}

// NameValue is one bar in a top-N list.
type NameValue struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
}

// LibraryHealth computes Health. derivedBytes is the size of thumbnails and previews on disk.
func (s *Store) LibraryHealth(ctx context.Context, derivedBytes int64) (*Health, error) {
	h := &Health{Issues: make(map[string]int, len(Issues))}
	h.Storage.Thumbnails = derivedBytes

	names := make([]string, 0, len(Issues))
	for name := range Issues {
		names = append(names, name)
	}
	slices.Sort(names)

	var filters strings.Builder
	counts := make([]int, len(names))
	dest := []any{&h.Photos, &h.Videos, &h.Storage.Originals}
	for i, name := range names {
		fmt.Fprintf(&filters, ", count(*) FILTER (WHERE %s)", Issues[name])
		dest = append(dest, &counts[i])
	}
	err := s.db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE media_type = 'photo'),
		count(*) FILTER (WHERE media_type = 'video'), COALESCE(sum(image_size), 0)::bigint`+
		filters.String()+" FROM images").Scan(dest...)
	if err != nil {
		return nil, err
	}
	for i, name := range names {
		h.Issues[name] = counts[i]
	}

	groups, err := s.Duplicates(ctx)
	if err != nil {
		return nil, err
	}
	h.Duplicates.Groups = len(groups)
	for _, g := range groups {
		for _, img := range g[1:] { // the oldest is the original; the rest are copies
			h.Duplicates.Copies++
			if img.ImageSize != nil {
				h.Duplicates.WastedBytes += *img.ImageSize
			}
		}
	}

	rows, err := s.db.Query(ctx, `SELECT camera_model, count(*) FROM images WHERE camera_model IS NOT NULL
		GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 5`)
	if err != nil {
		return nil, err
	}
	h.Cameras = []NameValue{}
	var nv NameValue
	_, err = forEachRow(rows, []any{&nv.Name, &nv.Value}, func() { h.Cameras = append(h.Cameras, nv) })
	return h, err
}
