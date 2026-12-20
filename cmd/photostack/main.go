// Command photostack runs the PhotoStack server: the API, the indexer and the web app.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/myselfmankar/photostack/internal/api"
	"github.com/myselfmankar/photostack/internal/config"
	"github.com/myselfmankar/photostack/internal/database"
	"github.com/myselfmankar/photostack/internal/demo"
	"github.com/myselfmankar/photostack/internal/geocode"
	"github.com/myselfmankar/photostack/internal/indexer"
	"github.com/myselfmankar/photostack/internal/storage"
	"github.com/myselfmankar/photostack/internal/store"
	"github.com/myselfmankar/photostack/internal/tagger"
	"github.com/myselfmankar/photostack/internal/thumbnail"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("photostack stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		return err
	}

	files, err := storage.New(cfg.UploadsDir)
	if err != nil {
		return err
	}
	if err := thumbnail.Startup(); err != nil {
		return err
	}
	defer thumbnail.Shutdown()

	// Interfaces stay nil (not a nil pointer) when a feature is off.
	var geo indexer.Geocoder
	if cfg.GeocodingEnabled {
		geo = geocode.New()
	}
	var tags indexer.Tagger
	if cfg.GeminiAPIKey != "" {
		tags = tagger.New(cfg.GeminiAPIKey)
		log.Info("AI tagging is on")
	}

	st := store.New(pool)
	ix := indexer.New(st, files, geo, tags, log)
	ix.Start(ctx, min(runtime.NumCPU(), 4))

	if cfg.DemoMode {
		n, err := demo.CopyPhotos(cfg.DemoDir, files.Root)
		if err != nil {
			return err
		}
		log.Info("demo mode: read-only", "photos copied", n)
	}
	// Scan in the background so the API is usable while a large library is indexed.
	go func() {
		if err := ix.Scan(ctx); err != nil {
			log.Error("library scan", "err", err)
			return
		}
		if cfg.DemoMode {
			if err := demo.SeedAlbums(ctx, st, filepath.Join(cfg.DemoDir, "albums.json"), log); err != nil {
				log.Error("seed demo albums", "err", err)
			}
		}
	}()

	srv := &http.Server{
		Addr: ":" + cfg.Port,
		Handler: api.New(api.Config{
			Store: st, Files: files, Indexer: ix,
			DemoMode: cfg.DemoMode, StaticDir: cfg.StaticDir, Log: log,
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	ix.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
