package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/myselfmankar/photostack/internal/media"
)

// Issues are things an owner may want to fix in the library. Each is a SQL
// condition, so the count on the Library page and the list you get by clicking
// it can never disagree.
var Issues = map[string]string{
	"failed":             "status = 'failed'",
	"no_date":            "status = 'completed' AND date_taken IS NULL",
	"no_location":        "status = 'completed' AND latitude IS NULL",
	"flagged":            "status = 'completed' AND (edited_with IS NOT NULL OR trailing_bytes > 0)",
	"video_no_thumbnail": "status = 'completed' AND media_type = 'video' AND width IS NULL",
}

var imageOrder = map[string]string{
	"upload_date":     "upload_date DESC",
	"upload_date_asc": "upload_date ASC",
	"date_taken":      "date_taken DESC NULLS LAST",
	"date_taken_asc":  "date_taken ASC NULLS LAST",
	"filename":        "filename ASC",
}

// searchStopWords are ignored in search queries ("photos from goa" -> "goa").
var searchStopWords = map[string]bool{
	"in": true, "and": true, "the": true, "of": true, "show": true, "me": true, "find": true,
	"pictures": true, "images": true, "photos": true, "my": true, "from": true, "taken": true,
	"a": true, "with": true,
}

// ImageFilter selects and orders images in ListImages. Zero values mean "any".
type ImageFilter struct {
	Skip, Limit int
	SortBy      string
	Camera      string // substring of camera_model
	Location    string // substring of address
	Year, Month int    // date taken
	Favorite    *bool
	Status      string
	Issue       string // a key of Issues
}

// where builds a WHERE clause from conditions that use $1, $2, ... in order.
type where struct {
	conds []string
	args  []any
}

func (w *where) add(cond string, args ...any) {
	for _, a := range args {
		w.args = append(w.args, a)
		cond = strings.Replace(cond, "?", fmt.Sprintf("$%d", len(w.args)), 1)
	}
	w.conds = append(w.conds, cond)
}

func (w *where) String() string {
	if len(w.conds) == 0 {
		return ""
	}
	return "WHERE " + strings.Join(w.conds, " AND ")
}

// ListImages returns one page of images matching f.
func (s *Store) ListImages(ctx context.Context, f ImageFilter) ([]Image, error) {
	var w where
	if cond, ok := Issues[f.Issue]; ok {
		w.add(cond)
	}
	if f.Camera != "" {
		w.add("camera_model ILIKE '%' || ? || '%'", f.Camera)
	}
	if f.Location != "" {
		w.add("address ILIKE '%' || ? || '%'", f.Location)
	}
	if f.Year != 0 {
		w.add("EXTRACT(YEAR FROM date_taken) = ? AND EXTRACT(MONTH FROM date_taken) = ?", f.Year, f.Month)
	}
	if f.Favorite != nil {
		w.add("is_favorite = ?", *f.Favorite)
	}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	order, ok := imageOrder[f.SortBy]
	if !ok {
		order = imageOrder["upload_date"]
	}
	n := len(w.args)
	tail := fmt.Sprintf("%s ORDER BY %s, id DESC OFFSET $%d LIMIT $%d", w.String(), order, n+1, n+2)
	return s.queryImages(ctx, tail, append(w.args, f.Skip, f.Limit)...)
}

// Search returns images where every word matches the filename, a tag, the camera, or the address.
func (s *Store) Search(ctx context.Context, q string, limit int) ([]Image, error) {
	var w where
	for _, word := range strings.Fields(strings.ToLower(q)) {
		if searchStopWords[word] {
			continue
		}
		w.add(`(filename ILIKE '%' || ? || '%' OR camera_model ILIKE '%' || ? || '%'
			OR address ILIKE '%' || ? || '%'
			OR EXISTS (SELECT 1 FROM image_tags it JOIN tags t ON t.id = it.tag_id
			           WHERE it.image_id = images.id AND t.name ILIKE '%' || ? || '%'))`,
			word, word, word, word)
	}
	if len(w.conds) == 0 {
		return []Image{}, nil
	}
	n := len(w.args)
	return s.queryImages(ctx, fmt.Sprintf("%s ORDER BY upload_date DESC, id DESC LIMIT $%d", w.String(), n+1),
		append(w.args, limit)...)
}

// ImageByID returns one image, or ErrNotFound.
func (s *Store) ImageByID(ctx context.Context, id int64) (*Image, error) {
	return s.queryImage(ctx, "WHERE id = $1", id)
}

// ImageByFilename returns the image stored under this name, or ErrNotFound.
func (s *Store) ImageByFilename(ctx context.Context, name string) (*Image, error) {
	return s.queryImage(ctx, "WHERE filename = $1", name)
}

// ImageBySHA256 returns an image with exactly this content, or ErrNotFound.
func (s *Store) ImageBySHA256(ctx context.Context, digest string) (*Image, error) {
	return s.queryImage(ctx, "WHERE sha256 = $1 ORDER BY id", digest)
}

// ImagesByIDs returns the images that exist among ids, newest upload first.
func (s *Store) ImagesByIDs(ctx context.Context, ids []int64) ([]Image, error) {
	return s.queryImages(ctx, "WHERE id = ANY($1) ORDER BY upload_date DESC, id DESC", ids)
}

// FilenameTaken reports whether a row with this filename exists.
func (s *Store) FilenameTaken(ctx context.Context, name string) (bool, error) {
	var taken bool
	err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM images WHERE filename = $1)", name).Scan(&taken)
	return taken, err
}

// ToggleFavorites flips is_favorite on every image in ids and returns the changed images.
func (s *Store) ToggleFavorites(ctx context.Context, ids []int64) ([]Image, error) {
	if _, err := s.db.Exec(ctx, "UPDATE images SET is_favorite = NOT is_favorite WHERE id = ANY($1)", ids); err != nil {
		return nil, err
	}
	return s.ImagesByIDs(ctx, ids)
}

// DeleteImages deletes rows and returns the filenames that existed, so their files can be removed.
func (s *Store) DeleteImages(ctx context.Context, ids []int64) ([]string, error) {
	rows, err := s.db.Query(ctx, "DELETE FROM images WHERE id = ANY($1) RETURNING filename", ids)
	if err != nil {
		return nil, err
	}
	var names []string
	var name string
	_, err = forEachRow(rows, []any{&name}, func() { names = append(names, name) })
	return names, err
}

// --- Indexing -------------------------------------------------------------------

// QueueFile makes sure a row exists for the file and is marked "processing".
// It returns the row id and whether it needs indexing (false when already completed).
func (s *Store) QueueFile(ctx context.Context, name, mediaType string) (int64, bool, error) {
	var id int64
	var status string
	err := s.db.QueryRow(ctx, "SELECT id, status FROM images WHERE filename = $1", name).Scan(&id, &status)
	switch {
	case err == nil && status == "completed":
		return id, false, nil
	case err == nil:
		return id, true, s.SetStatus(ctx, "processing", id)
	case notFound(err) != ErrNotFound:
		return 0, false, err
	}
	err = s.db.QueryRow(ctx,
		"INSERT INTO images (filename, status, media_type) VALUES ($1, 'processing', $2) RETURNING id",
		name, mediaType).Scan(&id)
	return id, true, err
}

// SetStatus sets the status of every image in ids.
func (s *Store) SetStatus(ctx context.Context, status string, ids ...int64) error {
	_, err := s.db.Exec(ctx, "UPDATE images SET status = $1 WHERE id = ANY($2)", status, ids)
	return err
}

// SaveIndexResult stores what the indexer extracted and marks the image completed.
func (s *Store) SaveIndexResult(ctx context.Context, id int64, md media.Metadata) error {
	_, err := s.db.Exec(ctx, `
		UPDATE images SET status = 'completed', media_type = $2,
			width = $3, height = $4, image_size = $5, duration = $6,
			fingerprint = $7, sha256 = $8, edited_with = $9, trailing_bytes = $10,
			date_taken = $11, camera_model = $12, lens_model = $13, f_number = $14,
			exposure_time = $15, iso = $16, focal_length = $17, latitude = $18, longitude = $19
		WHERE id = $1`,
		id, md.MediaType, md.Width, md.Height, md.Size, md.Duration,
		md.Fingerprint, md.SHA256, md.EditedWith, md.TrailingBytes,
		md.DateTaken, md.CameraModel, md.LensModel, md.FNumber,
		md.ExposureTime, md.ISO, md.FocalLength, md.Latitude, md.Longitude)
	return err
}

// SetTags replaces an image's tags, creating tags that don't exist yet.
func (s *Store) SetTags(ctx context.Context, id int64, names []string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit

	if _, err := tx.Exec(ctx, "DELETE FROM image_tags WHERE image_id = $1", id); err != nil {
		return err
	}
	for _, name := range names {
		var tagID int64
		err := tx.QueryRow(ctx, `INSERT INTO tags (name) VALUES ($1)
			ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name RETURNING id`, name).Scan(&tagID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO image_tags VALUES ($1, $2) ON CONFLICT DO NOTHING", id, tagID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// GeoPoint is an image waiting for a street address.
type GeoPoint struct {
	ID                  int64
	Latitude, Longitude float64
}

// MissingAddresses lists images that have GPS but no address yet.
func (s *Store) MissingAddresses(ctx context.Context) ([]GeoPoint, error) {
	rows, err := s.db.Query(ctx, `SELECT id, latitude, longitude FROM images
		WHERE latitude IS NOT NULL AND longitude IS NOT NULL AND address IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var points []GeoPoint
	var p GeoPoint
	_, err = forEachRow(rows, []any{&p.ID, &p.Latitude, &p.Longitude}, func() { points = append(points, p) })
	return points, err
}

// SetAddress stores the looked-up street address.
func (s *Store) SetAddress(ctx context.Context, id int64, address string) error {
	_, err := s.db.Exec(ctx, "UPDATE images SET address = $2 WHERE id = $1", id, address)
	return err
}

// IDsWithIssue lists the ids of images with this issue (a key of Issues).
func (s *Store) IDsWithIssue(ctx context.Context, issue string) ([]int64, error) {
	cond, ok := Issues[issue]
	if !ok {
		return nil, fmt.Errorf("unknown issue %q", issue)
	}
	rows, err := s.db.Query(ctx, "SELECT id FROM images WHERE "+cond+" ORDER BY id")
	if err != nil {
		return nil, err
	}
	var ids []int64
	var id int64
	_, err = forEachRow(rows, []any{&id}, func() { ids = append(ids, id) })
	return ids, err
}
