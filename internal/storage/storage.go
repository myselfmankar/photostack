// Package storage is the only code that knows how the uploads folder is laid out.
//
// Layout (served at /uploads):
//
//	<name>.<ext>              original file
//	thumbnails/<stem>.webp    400px thumbnail for grids
//	previews/<stem>.webp      1920px preview, only for formats browsers can't show (HEIC)
package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// URLPrefix is where the uploads folder is served.
const URLPrefix = "/uploads"

var (
	photoExtensions = []string{".png", ".jpg", ".jpeg", ".heic", ".heif"}
	videoExtensions = []string{".mp4", ".mov", ".m4v", ".webm"}
	needsPreview    = []string{".heic", ".heif"}
)

// Storage locates files under one uploads folder.
type Storage struct {
	Root string
}

// New creates the folder layout under root if it doesn't exist yet.
func New(root string) (*Storage, error) {
	s := &Storage{Root: root}
	for _, dir := range []string{root, s.thumbnails(), s.previews()} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return s, nil
}

func (s *Storage) thumbnails() string { return filepath.Join(s.Root, "thumbnails") }
func (s *Storage) previews() string   { return filepath.Join(s.Root, "previews") }

// OriginalPath is where the uploaded file itself lives.
func (s *Storage) OriginalPath(name string) string { return filepath.Join(s.Root, name) }

// ThumbnailPath is the 400px WebP thumbnail.
func (s *Storage) ThumbnailPath(name string) string {
	return filepath.Join(s.thumbnails(), stem(name)+".webp")
}

// PreviewPath is the 1920px WebP preview (HEIC only).
func (s *Storage) PreviewPath(name string) string {
	return filepath.Join(s.previews(), stem(name)+".webp")
}

// Exists reports whether an original with this name is on disk.
func (s *Storage) Exists(name string) bool {
	_, err := os.Stat(s.OriginalPath(name))
	return err == nil
}

// Delete removes the original and every derived file. Missing files are fine.
func (s *Storage) Delete(name string) error {
	var errs []error
	for _, p := range []string{s.OriginalPath(name), s.ThumbnailPath(name), s.PreviewPath(name)} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// DerivedSize is the number of bytes used by thumbnails and previews.
func (s *Storage) DerivedSize() int64 {
	var total int64
	for _, dir := range []string{s.thumbnails(), s.previews()} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if info, err := e.Info(); err == nil && !info.IsDir() {
				total += info.Size()
			}
		}
	}
	return total
}

// ThumbnailURL is the browser URL of a file's thumbnail.
func ThumbnailURL(name string) string {
	return URLPrefix + "/thumbnails/" + stem(name) + ".webp"
}

// DisplayURL is the full-size URL the browser can show: the original, or the WebP preview for HEIC.
func DisplayURL(name string) string {
	if NeedsPreview(name) {
		return URLPrefix + "/previews/" + stem(name) + ".webp"
	}
	return URLPrefix + "/" + name
}

// IsSupported reports whether the file is a photo or video PhotoStack can index.
func IsSupported(name string) bool { return hasExt(name, photoExtensions) || IsVideo(name) }

// IsVideo reports whether the file is a video.
func IsVideo(name string) bool { return hasExt(name, videoExtensions) }

// NeedsPreview reports whether browsers can't show the original, so a WebP preview is made.
func NeedsPreview(name string) bool { return hasExt(name, needsPreview) }

// SafeFilename returns the bare file name of an upload, or false if it isn't usable.
// Clients choose the name, so "../../etc/x.jpg" or a Windows path must never
// become a path outside the uploads folder.
func SafeFilename(raw string) (string, bool) {
	name := strings.ReplaceAll(raw, `\`, "/")
	name = name[strings.LastIndex(name, "/")+1:]
	name = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || strings.HasPrefix(name, ".") || utf8.RuneCountInString(name) > 200 {
		return "", false
	}
	return name, true
}

// UniqueFilename returns name, or "name (2).ext", "name (3).ext", ...: the first one taken says is free.
func UniqueFilename(name string, taken func(string) bool) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	candidate := name
	for n := 2; taken(candidate); n++ {
		candidate = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
	return candidate
}

func stem(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

func hasExt(name string, exts []string) bool {
	return slices.Contains(exts, strings.ToLower(filepath.Ext(name)))
}
