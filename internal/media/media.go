// Package media reads what's inside a photo or video: EXIF, GPS, a visual
// fingerprint, and (through the ffmpeg command line) video metadata and frames.
// It is pure Go apart from calling ffmpeg; image resizing lives in package thumbnail.
package media

import "time"

// Metadata is everything the indexer stores about one file. Nil means unknown.
type Metadata struct {
	MediaType     string
	Width         *int
	Height        *int
	Size          *int64
	Duration      *float64
	Fingerprint   *string
	SHA256        *string
	EditedWith    *string
	TrailingBytes *int64

	DateTaken    *time.Time
	CameraModel  *string
	LensModel    *string
	FNumber      *float64
	ExposureTime *string
	ISO          *int
	FocalLength  *string

	Latitude  *float64
	Longitude *float64
}

// ptr returns a pointer to v, or nil for the zero value (so "" and 0 mean "unknown").
func ptr[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}
