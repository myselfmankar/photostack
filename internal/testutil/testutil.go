// Package testutil builds test images with real EXIF data, and a clean test database.
package testutil

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/myselfmankar/photostack/internal/database"
)

// JPEGOptions describes a generated test photo. Zero values are left out of the EXIF.
type JPEGOptions struct {
	Color         color.RGBA
	Width, Height int
	Camera        string   // EXIF Model
	Taken         string   // "2024:03:01 10:00:00"
	Lat, Lon      *float64 // GPS
	// Pattern draws soft waves instead of a flat colour, so the fingerprint isn't all zeros.
	Pattern bool
}

// JPEG returns an encoded JPEG with the requested EXIF fields.
func JPEG(t testing.TB, o JPEGOptions) []byte {
	t.Helper()
	if o.Width == 0 {
		o.Width, o.Height = 64, 48
	}
	img := image.NewRGBA(image.Rect(0, 0, o.Width, o.Height))
	for y := range o.Height {
		for x := range o.Width {
			c := o.Color
			c.A = 255
			if o.Pattern {
				fx, fy := float64(x)/float64(o.Width), float64(y)/float64(o.Height)
				c.R = uint8(128 + 100*math.Sin(fx*2*math.Pi*2.3))
				c.G = uint8(128 + 100*math.Cos(fy*2*math.Pi*1.7))
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	tiff := exifTIFF(o)
	if tiff == nil {
		return data
	}
	// Insert an APP1 "Exif" segment right after the SOI marker.
	app1 := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(2+6+len(tiff)))
	app1 = append(app1, "Exif\x00\x00"...)
	app1 = append(app1, tiff...)
	return append(append(append([]byte{}, data[:2]...), app1...), data[2:]...)
}

type ifdEntry struct {
	tag, typ uint16
	count    uint32
	data     []byte
}

func ascii(tag uint16, s string) ifdEntry {
	return ifdEntry{tag, 2, uint32(len(s) + 1), append([]byte(s), 0)}
}

func long(tag uint16, v uint32) ifdEntry {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return ifdEntry{tag, 4, 1, b}
}

// dms encodes decimal degrees as three EXIF rationals (degrees, minutes, seconds).
func dms(tag uint16, deg float64) ifdEntry {
	deg = math.Abs(deg)
	d := math.Floor(deg)
	m := math.Floor((deg - d) * 60)
	s := ((deg-d)*60 - m) * 60
	b := make([]byte, 0, 24)
	for _, r := range [][2]uint32{{uint32(d), 1}, {uint32(m), 1}, {uint32(math.Round(s * 10000)), 10000}} {
		b = binary.LittleEndian.AppendUint32(b, r[0])
		b = binary.LittleEndian.AppendUint32(b, r[1])
	}
	return ifdEntry{tag, 5, 3, b}
}

// exifTIFF builds a little-endian TIFF block: IFD0 (Model), the Exif IFD
// (DateTimeOriginal) and the GPS IFD. Nil when there's nothing to write.
func exifTIFF(o JPEGOptions) []byte {
	var ifd0, exifIFD, gpsIFD []ifdEntry
	if o.Camera != "" {
		ifd0 = append(ifd0, ascii(0x0110, o.Camera))
	}
	if o.Taken != "" {
		exifIFD = append(exifIFD, ascii(0x9003, o.Taken))
	}
	if o.Lat != nil && o.Lon != nil {
		ns, ew := "N", "E"
		if *o.Lat < 0 {
			ns = "S"
		}
		if *o.Lon < 0 {
			ew = "W"
		}
		gpsIFD = []ifdEntry{ascii(0x0001, ns), dms(0x0002, *o.Lat), ascii(0x0003, ew), dms(0x0004, *o.Lon)}
	}
	if ifd0 == nil && exifIFD == nil && gpsIFD == nil {
		return nil
	}

	size := func(n int) uint32 { return uint32(2 + 12*n + 4) }
	// IFD0 gets pointer entries to the other IFDs, so count them first.
	n0 := len(ifd0) + 1
	if gpsIFD != nil {
		n0++
	}
	off0 := uint32(8)
	offExif := off0 + size(n0)
	offGPS := offExif + size(len(exifIFD))
	dataStart := offGPS
	if gpsIFD != nil {
		dataStart += size(len(gpsIFD))
	}
	ifd0 = append(ifd0, long(0x8769, offExif))
	if gpsIFD != nil {
		ifd0 = append(ifd0, long(0x8825, offGPS))
	}

	var out, data bytes.Buffer
	out.WriteString("II*\x00")
	_ = binary.Write(&out, binary.LittleEndian, off0)
	for _, ifd := range [][]ifdEntry{ifd0, exifIFD, gpsIFD} {
		if ifd == nil {
			continue
		}
		_ = binary.Write(&out, binary.LittleEndian, uint16(len(ifd)))
		for _, e := range ifd {
			_ = binary.Write(&out, binary.LittleEndian, e.tag)
			_ = binary.Write(&out, binary.LittleEndian, e.typ)
			_ = binary.Write(&out, binary.LittleEndian, e.count)
			if len(e.data) <= 4 {
				v := make([]byte, 4)
				copy(v, e.data)
				out.Write(v)
			} else {
				_ = binary.Write(&out, binary.LittleEndian, dataStart+uint32(data.Len()))
				data.Write(e.data)
				if data.Len()%2 == 1 {
					data.WriteByte(0)
				}
			}
		}
		_ = binary.Write(&out, binary.LittleEndian, uint32(0)) // no next IFD
	}
	out.Write(data.Bytes())
	return out.Bytes()
}

// Ptr returns a pointer to v.
func Ptr[T any](v T) *T { return &v }

// Database connects to TEST_DATABASE_URL with an empty, migrated schema.
// The test is skipped when the variable isn't set.
func Database(t testing.TB) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set (run the tests with: docker compose run --rm test)")
	}
	ctx := context.Background()
	pool, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, "DROP SCHEMA public CASCADE; CREATE SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}
