// Package thumbnail makes WebP thumbnails and previews with libvips (via govips).
// libvips reads JPEG, PNG and HEIC, and writes WebP, which Go's standard library can't.
package thumbnail

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"

	"github.com/davidbyttow/govips/v2/vips"
)

const (
	thumbnailSize    = 400
	previewSize      = 1920
	thumbnailQuality = 80
	previewQuality   = 85
)

// Startup initialises libvips. Call once before any other function.
func Startup() error {
	vips.LoggingSettings(nil, vips.LogLevelWarning)
	return vips.Startup(nil)
}

// Shutdown releases libvips.
func Shutdown() { vips.Shutdown() }

// Result describes the image a thumbnail was made from.
type Result struct {
	Width, Height int // after applying the EXIF rotation
	// Small is the decoded thumbnail, for fingerprinting without decoding the original again.
	Small image.Image
}

// FromFile writes the thumbnail of the photo at src to thumbPath, and a preview
// to previewPath unless it's empty. Phone rotation flags are applied.
func FromFile(src, thumbPath, previewPath string) (Result, error) {
	img, err := vips.NewImageFromFile(src)
	if err != nil {
		return Result{}, fmt.Errorf("open image: %w", err)
	}
	return write(img, thumbPath, previewPath)
}

// FromBytes is FromFile for an encoded image in memory (a video frame).
func FromBytes(data []byte, thumbPath string) (Result, error) {
	img, err := vips.NewImageFromBuffer(data)
	if err != nil {
		return Result{}, fmt.Errorf("open image: %w", err)
	}
	return write(img, thumbPath, "")
}

func write(img *vips.ImageRef, thumbPath, previewPath string) (Result, error) {
	defer img.Close()
	if err := img.AutoRotate(); err != nil {
		return Result{}, fmt.Errorf("rotate: %w", err)
	}
	res := Result{Width: img.Width(), Height: img.Height()}

	if previewPath != "" {
		if _, err := resizeTo(img, previewSize, previewQuality, previewPath); err != nil {
			return Result{}, fmt.Errorf("preview: %w", err)
		}
	}
	small, err := resizeTo(img, thumbnailSize, thumbnailQuality, thumbPath)
	if err != nil {
		return Result{}, fmt.Errorf("thumbnail: %w", err)
	}
	res.Small = small
	return res, nil
}

// resizeTo shrinks a copy of img to fit in size x size (never enlarging),
// writes it as WebP, and returns the decoded result.
func resizeTo(img *vips.ImageRef, size, quality int, path string) (image.Image, error) {
	c, err := img.Copy()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if err := c.ThumbnailWithSize(size, size, vips.InterestingNone, vips.SizeDown); err != nil {
		return nil, err
	}

	params := vips.NewWebpExportParams()
	params.Quality = quality
	params.StripMetadata = true
	webp, _, err := c.ExportWebp(params)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, webp, 0o644); err != nil {
		return nil, err
	}

	pngData, _, err := c.ExportPng(vips.NewPngExportParams())
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(pngData))
}
