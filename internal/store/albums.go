package store

import (
	"context"
	"time"

	"github.com/myselfmankar/photostack/internal/storage"
)

// Month is an automatic album: every photo taken in one month. Months are not stored.
type Month struct {
	Year            int    `json:"year"`
	Month           int    `json:"month"`
	MonthName       string `json:"month_name"`
	ImageCount      int    `json:"image_count"`
	PreviewImageURL string `json:"preview_image_url"`
}

// AlbumSummary is an album in the albums list: a count and a cover, no photos.
type AlbumSummary struct {
	AlbumRef
	CreatedAt  Time    `json:"created_at"`
	ImageCount int     `json:"image_count"`
	CoverURL   *string `json:"cover_url"`
}

// Album is a custom album with its photos, oldest first.
type Album struct {
	AlbumRef
	CreatedAt Time    `json:"created_at"`
	Images    []Image `json:"images"`
}

// Months lists every month that has photos (by date taken), newest first.
func (s *Store) Months(ctx context.Context) ([]Month, error) {
	rows, err := s.db.Query(ctx, `
		SELECT EXTRACT(YEAR FROM date_taken)::int, EXTRACT(MONTH FROM date_taken)::int, count(*),
		       (array_agg(filename ORDER BY date_taken, id))[1]
		FROM images WHERE date_taken IS NOT NULL
		GROUP BY 1, 2 ORDER BY 1 DESC, 2 DESC`)
	if err != nil {
		return nil, err
	}
	months := []Month{}
	var m Month
	var first string
	_, err = forEachRow(rows, []any{&m.Year, &m.Month, &m.ImageCount, &first}, func() {
		m.MonthName = time.Month(m.Month).String()
		m.PreviewImageURL = storage.ThumbnailURL(first)
		months = append(months, m)
	})
	return months, err
}

// MonthImages lists the photos taken in one month, oldest first.
func (s *Store) MonthImages(ctx context.Context, year, month int) ([]Image, error) {
	return s.queryImages(ctx, `WHERE EXTRACT(YEAR FROM date_taken) = $1 AND EXTRACT(MONTH FROM date_taken) = $2
		ORDER BY date_taken, id`, year, month)
}

// Albums lists every custom album, newest first.
func (s *Store) Albums(ctx context.Context) ([]AlbumSummary, error) {
	rows, err := s.db.Query(ctx, `
		SELECT a.id, a.name, a.description, a.created_at,
		       (SELECT count(*) FROM album_images ai WHERE ai.album_id = a.id),
		       (SELECT i.filename FROM album_images ai JOIN images i ON i.id = ai.image_id
		        WHERE ai.album_id = a.id
		        ORDER BY i.date_taken ASC NULLS LAST, i.upload_date, i.id LIMIT 1)
		FROM albums a ORDER BY a.created_at DESC, a.id DESC`)
	if err != nil {
		return nil, err
	}
	albums := []AlbumSummary{}
	var a AlbumSummary
	var cover *string
	_, err = forEachRow(rows, []any{&a.ID, &a.Name, &a.Description, &a.CreatedAt, &a.ImageCount, &cover}, func() {
		a.CoverURL = nil
		if cover != nil {
			url := storage.ThumbnailURL(*cover)
			a.CoverURL = &url
		}
		albums = append(albums, a)
	})
	return albums, err
}

// Album returns one album with its photos, or ErrNotFound.
func (s *Store) Album(ctx context.Context, id int64) (*Album, error) {
	var a Album
	err := s.db.QueryRow(ctx, "SELECT id, name, description, created_at FROM albums WHERE id = $1", id).
		Scan(&a.ID, &a.Name, &a.Description, &a.CreatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	a.Images, err = s.queryImages(ctx, `JOIN album_images ai ON ai.image_id = images.id WHERE ai.album_id = $1
		ORDER BY images.date_taken ASC NULLS LAST, images.upload_date, images.id`, id)
	return &a, err
}

// AlbumCount is the number of custom albums.
func (s *Store) AlbumCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRow(ctx, "SELECT count(*) FROM albums").Scan(&n)
	return n, err
}

// CreateAlbum creates an empty album.
func (s *Store) CreateAlbum(ctx context.Context, name string, description *string) (*Album, error) {
	var id int64
	err := s.db.QueryRow(ctx, "INSERT INTO albums (name, description) VALUES ($1, $2) RETURNING id",
		name, description).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.Album(ctx, id)
}

// AlbumChanges is a PATCH: only non-nil fields change. SetDescription with a nil
// Description clears it.
type AlbumChanges struct {
	Name           *string
	SetDescription bool
	Description    *string
}

// UpdateAlbum applies changes and returns the album, or ErrNotFound.
func (s *Store) UpdateAlbum(ctx context.Context, id int64, c AlbumChanges) (*Album, error) {
	tag, err := s.db.Exec(ctx, `UPDATE albums SET
			name = COALESCE($2, name),
			description = CASE WHEN $3 THEN $4 ELSE description END
		WHERE id = $1`, id, c.Name, c.SetDescription, c.Description)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return s.Album(ctx, id)
}

// DeleteAlbum deletes the album only; its photos stay in the library.
func (s *Store) DeleteAlbum(ctx context.Context, id int64) error {
	tag, err := s.db.Exec(ctx, "DELETE FROM albums WHERE id = $1", id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// AddToAlbum adds photos, skipping ids that don't exist or are already in the album.
func (s *Store) AddToAlbum(ctx context.Context, albumID int64, imageIDs []int64) error {
	_, err := s.db.Exec(ctx, `INSERT INTO album_images (album_id, image_id)
		SELECT $1, id FROM images WHERE id = ANY($2) ON CONFLICT DO NOTHING`, albumID, imageIDs)
	return err
}

// RemoveFromAlbum takes photos out of an album (they stay in the library).
func (s *Store) RemoveFromAlbum(ctx context.Context, albumID int64, imageIDs []int64) error {
	_, err := s.db.Exec(ctx, "DELETE FROM album_images WHERE album_id = $1 AND image_id = ANY($2)", albumID, imageIDs)
	return err
}
