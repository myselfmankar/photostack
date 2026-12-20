package media

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/rwcarlsen/goexif/exif"
	"github.com/rwcarlsen/goexif/tiff"

	"github.com/myselfmankar/photostack/internal/integrity"
)

const exifDateLayout = "2006:01:02 15:04:05"

// ErrNoEXIF means the file carries no EXIF block.
var ErrNoEXIF = errors.New("no EXIF data")

// ReadEXIF fills camera, exposure, date and GPS fields of md from the file's bytes.
//
// It looks for the "Exif\0\0" block anywhere in the file, which covers JPEG
// (APP1 segment) and HEIC (Exif item) alike.
func ReadEXIF(data []byte, md *Metadata) error {
	i := bytes.Index(data, []byte("Exif\x00\x00"))
	if i == -1 {
		return ErrNoEXIF
	}
	x, err := exif.Decode(bytes.NewReader(data[i+6:]))
	if err != nil && x == nil {
		return fmt.Errorf("decode EXIF: %w", err)
	}

	md.DateTaken = exifDate(x)
	md.CameraModel = ptr(text(x, exif.Model))
	md.LensModel = ptr(text(x, exif.LensModel))
	md.FNumber = ptr(ratio(x, exif.FNumber))
	md.ExposureTime = ptr(Shutter(ratio(x, exif.ExposureTime)))
	if tag, err := x.Get(exif.ISOSpeedRatings); err == nil {
		if iso, err := tag.Int(0); err == nil {
			md.ISO = ptr(iso)
		}
	}
	if focal := ratio(x, exif.FocalLength); focal > 0 {
		md.FocalLength = ptr(fmt.Sprintf("%g mm", focal))
	}
	md.EditedWith = ptr(integrity.EditedWith(text(x, exif.Software)))
	if lat, lon, err := x.LatLong(); err == nil && !math.IsNaN(lat) && !math.IsNaN(lon) {
		md.Latitude, md.Longitude = &lat, &lon
	}
	return nil
}

// Shutter formats an exposure time the way photographers write it: 0.00055 -> "1/1818 s", 2 -> "2 s".
func Shutter(seconds float64) string {
	switch {
	case seconds <= 0:
		return ""
	case seconds < 1:
		return fmt.Sprintf("1/%d s", int(math.Round(1/seconds)))
	default:
		return fmt.Sprintf("%g s", seconds)
	}
}

// exifDate is DateTimeOriginal, else DateTime. EXIF dates have no time zone; they're kept as-is.
func exifDate(x *exif.Exif) *time.Time {
	for _, field := range []exif.FieldName{exif.DateTimeOriginal, exif.DateTime} {
		if t, err := time.Parse(exifDateLayout, text(x, field)); err == nil {
			return &t
		}
	}
	return nil
}

func text(x *exif.Exif, field exif.FieldName) string {
	tag, err := x.Get(field)
	if err != nil || tag.Format() != tiff.StringVal {
		return ""
	}
	s, _ := tag.StringVal()
	return strings.TrimSpace(strings.TrimRight(s, "\x00"))
}

// ratio reads an EXIF rational (f/1.8 is stored as 18/10); 0 if missing.
func ratio(x *exif.Exif, field exif.FieldName) float64 {
	tag, err := x.Get(field)
	if err != nil {
		return 0
	}
	num, den, err := tag.Rat2(0)
	if err != nil || den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}
