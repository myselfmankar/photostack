// Package indexer turns a file in the uploads folder into a fully described database row.
//
// For each photo it:
//  1. reads size, EXIF (camera, date, exposure) and GPS
//  2. writes a thumbnail, plus a preview if browsers can't show the format
//  3. saves everything and marks the row "completed"
//  4. optionally asks the AI tagger for tags
//
// A separate goroutine then looks up street addresses for new GPS positions.
// Steps after the save can fail without losing the photo.
package indexer

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/myselfmankar/photostack/internal/integrity"
	"github.com/myselfmankar/photostack/internal/media"
	"github.com/myselfmankar/photostack/internal/storage"
	"github.com/myselfmankar/photostack/internal/store"
	"github.com/myselfmankar/photostack/internal/thumbnail"
)

// Geocoder looks up a street address for a GPS position.
type Geocoder interface {
	Address(ctx context.Context, lat, lon float64) (string, error)
}

// Tagger suggests descriptive tags for a WebP image.
type Tagger interface {
	Tags(ctx context.Context, webp []byte) ([]string, error)
}

// Indexer indexes files on a pool of worker goroutines.
type Indexer struct {
	store    *store.Store
	files    *storage.Storage
	geocoder Geocoder // nil: geocoding off
	tagger   Tagger   // nil: tagging off
	log      *slog.Logger

	jobs    chan job
	geoWake chan struct{}
	wg      sync.WaitGroup
}

type job struct {
	id       int64
	filename string
}

// New returns an Indexer. geocoder and tagger may be nil to turn those steps off.
func New(st *store.Store, files *storage.Storage, geocoder Geocoder, tagger Tagger, log *slog.Logger) *Indexer {
	return &Indexer{
		store:    st,
		files:    files,
		geocoder: geocoder,
		tagger:   tagger,
		log:      log,
		jobs:     make(chan job, 1024),
		geoWake:  make(chan struct{}, 1),
	}
}

// Start runs workers indexing goroutines and the geocoder until ctx is cancelled.
func (ix *Indexer) Start(ctx context.Context, workers int) {
	for range workers {
		ix.wg.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case j := <-ix.jobs:
					ix.Index(ctx, j.id, j.filename)
				}
			}
		})
	}
	if ix.geocoder != nil {
		ix.wg.Go(func() { ix.runGeocoder(ctx) })
	}
}

// Wait blocks until every goroutine started by Start has returned.
func (ix *Indexer) Wait() { ix.wg.Wait() }

// Queue makes sure the file has a "processing" row and schedules it for indexing.
// Already-indexed files are left alone. It returns the row id.
func (ix *Indexer) Queue(ctx context.Context, filename string) (int64, error) {
	mediaType := "photo"
	if storage.IsVideo(filename) {
		mediaType = "video"
	}
	id, needed, err := ix.store.QueueFile(ctx, filename, mediaType)
	if err != nil || !needed {
		return id, err
	}
	return id, ix.enqueue(ctx, job{id, filename})
}

// Reindex indexes these images again from their files (after a failure, or once ffmpeg exists).
func (ix *Indexer) Reindex(ctx context.Context, ids []int64) error {
	images, err := ix.store.ImagesByIDs(ctx, ids)
	if err != nil {
		return err
	}
	if err := ix.store.SetStatus(ctx, "processing", ids...); err != nil {
		return err
	}
	for _, img := range images {
		if err := ix.enqueue(ctx, job{img.ID, img.Filename}); err != nil {
			return err
		}
	}
	return nil
}

func (ix *Indexer) enqueue(ctx context.Context, j job) error {
	select {
	case ix.jobs <- j:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Scan queues every new or unfinished file in the uploads folder (run at startup).
func (ix *Indexer) Scan(ctx context.Context) error {
	entries, err := os.ReadDir(ix.files.Root)
	if err != nil {
		return err
	}
	queued := 0
	for _, e := range entries { // ReadDir returns names in sorted order
		if e.Type().IsRegular() && storage.IsSupported(e.Name()) {
			if _, err := ix.Queue(ctx, e.Name()); err != nil {
				return err
			}
			queued++
		}
	}
	ix.log.Info("library scan finished", "files", queued)
	ix.wakeGeocoder()
	return nil
}

// Index reads one file and stores the result. Failures mark the row "failed".
func (ix *Indexer) Index(ctx context.Context, id int64, filename string) {
	var md media.Metadata
	var err error
	if storage.IsVideo(filename) {
		md, err = ix.readVideo(ctx, filename)
	} else {
		md, err = ix.readPhoto(filename)
	}
	if err == nil {
		err = ix.store.SaveIndexResult(ctx, id, md)
	}
	if err != nil {
		ix.log.Error("indexing failed", "file", filename, "err", err)
		if err := ix.store.SetStatus(context.WithoutCancel(ctx), "failed", id); err != nil {
			ix.log.Error("mark failed", "file", filename, "err", err)
		}
		return
	}

	ix.tag(ctx, id, filename)
	if md.Latitude != nil {
		ix.wakeGeocoder()
	}
}

func (ix *Indexer) readPhoto(filename string) (media.Metadata, error) {
	path := ix.files.OriginalPath(filename)
	data, err := os.ReadFile(path)
	if err != nil {
		return media.Metadata{}, err
	}
	preview := ""
	if storage.NeedsPreview(filename) {
		preview = ix.files.PreviewPath(filename)
	}
	res, err := thumbnail.FromFile(path, ix.files.ThumbnailPath(filename), preview)
	if err != nil {
		return media.Metadata{}, err
	}

	size, fingerprint, digest := int64(len(data)), media.DHash(res.Small), integrity.SHA256(data)
	trailing := integrity.TrailingBytes(data)
	md := media.Metadata{
		MediaType:     "photo",
		Width:         &res.Width,
		Height:        &res.Height,
		Size:          &size,
		Fingerprint:   &fingerprint,
		SHA256:        &digest,
		TrailingBytes: &trailing,
	}
	if err := media.ReadEXIF(data, &md); err != nil && !errors.Is(err, media.ErrNoEXIF) {
		ix.log.Warn("could not read EXIF", "file", filename, "err", err) // not fatal
	}
	return md, nil
}

func (ix *Indexer) readVideo(ctx context.Context, filename string) (media.Metadata, error) {
	path := ix.files.OriginalPath(filename)
	info, err := os.Stat(path)
	if err != nil {
		return media.Metadata{}, err
	}
	digest, err := integrity.SHA256File(path)
	if err != nil {
		return media.Metadata{}, err
	}
	size := info.Size()
	md := media.Metadata{MediaType: "video", Size: &size, SHA256: &digest}
	if !media.FFmpegAvailable() {
		return md, nil // stored and playable, just without a thumbnail
	}

	if err := media.ProbeVideo(ctx, path, &md); err != nil {
		return md, err
	}
	at := 1.0 // a frame a little way in: the very first is often black
	if md.Duration != nil {
		at = min(at, *md.Duration/2)
	}
	frame, err := media.VideoFrame(ctx, path, at)
	if err != nil {
		return md, err
	}
	res, err := thumbnail.FromBytes(frame, ix.files.ThumbnailPath(filename))
	if err != nil {
		return md, err
	}
	fingerprint := media.DHash(res.Small)
	md.Fingerprint = &fingerprint
	return md, nil
}

func (ix *Indexer) tag(ctx context.Context, id int64, filename string) {
	if ix.tagger == nil {
		return
	}
	thumb, err := os.ReadFile(ix.files.ThumbnailPath(filename))
	if err != nil {
		return // videos without ffmpeg have no thumbnail
	}
	tags, err := ix.tagger.Tags(ctx, thumb)
	if err == nil {
		err = ix.store.SetTags(ctx, id, tags)
	}
	if err != nil {
		ix.log.Warn("tagging failed", "file", filename, "err", err)
	}
}

// wakeGeocoder asks the geocoder goroutine to look for photos without an address.
func (ix *Indexer) wakeGeocoder() {
	select {
	case ix.geoWake <- struct{}{}:
	default: // already woken
	}
}

func (ix *Indexer) runGeocoder(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ix.geoWake:
			ix.geocodeMissing(ctx)
		}
	}
}

// geocodeMissing fills in the address of every photo with GPS but no address,
// one request per second (Nominatim's limit).
func (ix *Indexer) geocodeMissing(ctx context.Context) {
	points, err := ix.store.MissingAddresses(ctx)
	if err != nil {
		ix.log.Error("list photos to geocode", "err", err)
		return
	}
	for _, p := range points {
		address, err := ix.geocoder.Address(ctx, p.Latitude, p.Longitude)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			ix.log.Warn("geocoding failed", "id", p.ID, "err", err)
			address = "Geocoding failed"
		}
		if err := ix.store.SetAddress(ctx, p.ID, address); err != nil {
			ix.log.Error("save address", "id", p.ID, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
