// Package store holds every database query. Handlers and the indexer call it;
// nothing else writes SQL. Queries are plain SQL run with pgx (no ORM).
package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/myselfmankar/photostack/internal/storage"
)

// ErrNotFound is returned when a looked-up row doesn't exist.
var ErrNotFound = errors.New("not found")

// Store runs queries against the Postgres pool.
type Store struct {
	db *pgxpool.Pool
}

// New returns a Store using pool.
func New(pool *pgxpool.Pool) *Store { return &Store{db: pool} }

// Time is a timestamp without time zone, sent to the browser as "2024-03-01T10:00:00".
type Time struct{ time.Time }

// ScanTimestamp lets pgx scan a Postgres timestamp into Time.
func (t *Time) ScanTimestamp(v pgtype.Timestamp) error {
	if !v.Valid {
		return errors.New("cannot scan NULL into store.Time")
	}
	t.Time = v.Time
	return nil
}

// MarshalJSON writes the time in ISO 8601 without a zone, like the dates in EXIF.
func (t Time) MarshalJSON() ([]byte, error) {
	return []byte(`"` + t.Format("2006-01-02T15:04:05.999999") + `"`), nil
}

// Tag is a descriptive label on a photo (from the optional AI tagger).
type Tag struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// AlbumRef is an album as listed on a photo.
type AlbumRef struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// Image is one photo or video with everything known about it.
type Image struct {
	ID         int64    `json:"id"`
	Filename   string   `json:"filename"`
	UploadDate Time     `json:"upload_date"`
	Status     string   `json:"status"`
	MediaType  string   `json:"media_type"`
	IsFavorite bool     `json:"is_favorite"`
	Duration   *float64 `json:"duration"`

	Width     *int   `json:"width"`
	Height    *int   `json:"height"`
	ImageSize *int64 `json:"image_size"`

	Fingerprint   *string `json:"-"`
	SHA256        *string `json:"sha256"`
	EditedWith    *string `json:"edited_with"`
	TrailingBytes *int64  `json:"trailing_bytes"`

	DateTaken    *Time    `json:"date_taken"`
	CameraModel  *string  `json:"camera_model"`
	LensModel    *string  `json:"lens_model"`
	FNumber      *float64 `json:"f_number"`
	ExposureTime *string  `json:"exposure_time"`
	ISO          *int     `json:"iso"`
	FocalLength  *string  `json:"focal_length"`

	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Address   *string  `json:"address"`

	Tags         []Tag      `json:"tags"`
	Albums       []AlbumRef `json:"albums"`
	ThumbnailURL string     `json:"thumbnail_url"`
	FullURL      string     `json:"full_url"`
}

// imageColumns is the SELECT list scanned by scanImage, in the same order.
const imageColumns = `images.id, images.filename, images.upload_date, images.status, images.media_type,
	images.is_favorite, images.duration, images.width, images.height, images.image_size,
	images.fingerprint, images.sha256, images.edited_with, images.trailing_bytes,
	images.date_taken, images.camera_model, images.lens_model, images.f_number,
	images.exposure_time, images.iso, images.focal_length,
	images.latitude, images.longitude, images.address`

func scanImage(row pgx.Row) (Image, error) {
	var img Image
	err := row.Scan(&img.ID, &img.Filename, &img.UploadDate, &img.Status, &img.MediaType,
		&img.IsFavorite, &img.Duration, &img.Width, &img.Height, &img.ImageSize,
		&img.Fingerprint, &img.SHA256, &img.EditedWith, &img.TrailingBytes,
		&img.DateTaken, &img.CameraModel, &img.LensModel, &img.FNumber,
		&img.ExposureTime, &img.ISO, &img.FocalLength,
		&img.Latitude, &img.Longitude, &img.Address)
	return img, err
}

// queryImages runs "SELECT <image columns> FROM images <tail>" and loads each image's tags and albums.
func (s *Store) queryImages(ctx context.Context, tail string, args ...any) ([]Image, error) {
	rows, err := s.db.Query(ctx, "SELECT "+imageColumns+" FROM images "+tail, args...)
	if err != nil {
		return nil, err
	}
	images, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Image, error) { return scanImage(r) })
	if err != nil {
		return nil, err
	}
	return images, s.attachRelations(ctx, images)
}

// queryImage is queryImages for exactly one row; ErrNotFound if there's none.
func (s *Store) queryImage(ctx context.Context, tail string, args ...any) (*Image, error) {
	images, err := s.queryImages(ctx, tail+" LIMIT 1", args...)
	if err != nil {
		return nil, err
	}
	if len(images) == 0 {
		return nil, ErrNotFound
	}
	return &images[0], nil
}

// attachRelations loads tags and albums for all images in two queries (not two per image),
// and fills in the URLs.
func (s *Store) attachRelations(ctx context.Context, images []Image) error {
	if len(images) == 0 {
		return nil
	}
	ids := make([]int64, len(images))
	byID := make(map[int64]*Image, len(images))
	for i := range images {
		img := &images[i]
		ids[i] = img.ID
		byID[img.ID] = img
		img.Tags, img.Albums = []Tag{}, []AlbumRef{}
		img.ThumbnailURL = storage.ThumbnailURL(img.Filename)
		img.FullURL = storage.DisplayURL(img.Filename)
	}

	rows, err := s.db.Query(ctx, `
		SELECT it.image_id, t.id, t.name FROM image_tags it JOIN tags t ON t.id = it.tag_id
		WHERE it.image_id = ANY($1) ORDER BY t.name`, ids)
	if err != nil {
		return err
	}
	var imageID int64
	var tag Tag
	if _, err := pgx.ForEachRow(rows, []any{&imageID, &tag.ID, &tag.Name}, func() error {
		byID[imageID].Tags = append(byID[imageID].Tags, tag)
		return nil
	}); err != nil {
		return err
	}

	rows, err = s.db.Query(ctx, `
		SELECT ai.image_id, a.id, a.name, a.description FROM album_images ai JOIN albums a ON a.id = ai.album_id
		WHERE ai.image_id = ANY($1) ORDER BY a.id`, ids)
	if err != nil {
		return err
	}
	var album AlbumRef
	_, err = pgx.ForEachRow(rows, []any{&imageID, &album.ID, &album.Name, &album.Description}, func() error {
		byID[imageID].Albums = append(byID[imageID].Albums, album)
		return nil
	})
	return err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// forEachRow scans every row into dest and calls fn after each one.
func forEachRow(rows pgx.Rows, dest []any, fn func()) (int64, error) {
	tag, err := pgx.ForEachRow(rows, dest, func() error { fn(); return nil })
	return tag.RowsAffected(), err
}
