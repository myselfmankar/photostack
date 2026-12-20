// Package demo sets up the public read-only demo: sample photos and example albums,
// so the demo doesn't look empty.
package demo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/myselfmankar/photostack/internal/storage"
	"github.com/myselfmankar/photostack/internal/store"
)

// CopyPhotos copies the photos and videos in srcDir into dstDir, never overwriting.
func CopyPhotos(srcDir, dstDir string) (int, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return 0, err
	}
	copied := 0
	for _, e := range entries {
		if !e.Type().IsRegular() || !storage.IsSupported(e.Name()) {
			continue
		}
		err := copyFile(filepath.Join(srcDir, e.Name()), filepath.Join(dstDir, e.Name()))
		switch {
		case errors.Is(err, fs.ErrExist):
		case err != nil:
			return copied, err
		default:
			copied++
		}
	}
	return copied, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // read-only

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close() //nolint:errcheck,gosec // already failing
		return err
	}
	return out.Close()
}

// SeedAlbums creates the albums in albumsFile ({"Album name": ["file.jpg", ...]}),
// only if there are no albums yet. Photos must already have rows (see indexer.Scan).
func SeedAlbums(ctx context.Context, st *store.Store, albumsFile string, log *slog.Logger) error {
	data, err := os.ReadFile(albumsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if n, err := st.AlbumCount(ctx); err != nil || n > 0 {
		return err
	}

	var albums map[string][]string
	if err := json.Unmarshal(data, &albums); err != nil {
		return fmt.Errorf("parse %s: %w", albumsFile, err)
	}
	for name, filenames := range albums {
		album, err := st.CreateAlbum(ctx, name, nil)
		if err != nil {
			return err
		}
		var ids []int64
		for _, f := range filenames {
			if img, err := st.ImageByFilename(ctx, f); err == nil {
				ids = append(ids, img.ID)
			}
		}
		if err := st.AddToAlbum(ctx, album.ID, ids); err != nil {
			return err
		}
		log.Info("demo album", "name", name, "photos", len(ids))
	}
	return nil
}
