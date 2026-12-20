// Package config reads PhotoStack's settings from environment variables.
package config

import (
	"errors"
	"os"
	"strconv"
)

// Config holds every setting the app reads at startup.
type Config struct {
	// DatabaseURL is a Postgres connection string (required).
	DatabaseURL string
	// UploadsDir holds originals, thumbnails/ and previews/.
	UploadsDir string
	// StaticDir holds the built React app. Skipped when it doesn't exist.
	StaticDir string
	// Port the HTTP server listens on.
	Port string
	// GeocodingEnabled looks up street addresses for GPS positions (OpenStreetMap Nominatim).
	GeocodingEnabled bool
	// GeminiAPIKey turns on optional AI tagging when set.
	GeminiAPIKey string
	// DemoMode makes the API read-only and seeds the library from DemoDir.
	DemoMode bool
	DemoDir  string
}

// Load reads the configuration from the environment.
func Load() (Config, error) {
	cfg := Config{
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		UploadsDir:       env("UPLOADS_DIR", "uploads"),
		StaticDir:        env("STATIC_DIR", "frontend/dist"),
		Port:             env("PORT", "8000"),
		GeocodingEnabled: envBool("GEOCODING_ENABLED", true),
		GeminiAPIKey:     os.Getenv("GEMINI_API_KEY"),
		DemoMode:         envBool("DEMO_MODE", false),
		DemoDir:          env("DEMO_DIR", "demo-photos"),
	}
	if cfg.DatabaseURL == "" {
		return cfg, errors.New("DATABASE_URL is required (a postgres:// connection string)")
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v, err := strconv.ParseBool(os.Getenv(key))
	if err != nil {
		return fallback
	}
	return v
}
