// Package geocode turns GPS coordinates into a street address with OpenStreetMap Nominatim.
//
// Nominatim is free but allows about one request per second, so callers look
// addresses up one at a time.
package geocode

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const defaultBaseURL = "https://nominatim.openstreetmap.org"

// Results stored when a lookup can't produce an address, so the photo isn't retried forever.
const (
	Unknown = "Unknown location"
	Failed  = "Geocoding failed"
)

// Client looks up addresses.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New returns a Client for the public Nominatim service.
func New() *Client {
	return &Client{BaseURL: defaultBaseURL, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// Address returns the street address at a position, Unknown when there's none,
// or an error when the lookup failed.
func (c *Client) Address(ctx context.Context, lat, lon float64) (string, error) {
	q := url.Values{
		"format": {"jsonv2"},
		"lat":    {strconv.FormatFloat(lat, 'f', -1, 64)},
		"lon":    {strconv.FormatFloat(lon, 'f', -1, 64)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/reverse?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "photostack") // Nominatim's usage policy requires one

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close() //nolint:errcheck // read-only
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("nominatim: %s", resp.Status)
	}

	var body struct {
		DisplayName string `json:"display_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("nominatim: %w", err)
	}
	if body.DisplayName == "" {
		return Unknown, nil
	}
	return body.DisplayName, nil
}
