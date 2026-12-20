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

// Place is what a lookup found at a position.
type Place struct {
	Address string // full display address
	City    string // city, town or village; "" if none
	Country string
}

// Lookup returns the place at a position (Address is Unknown when there's none),
// or an error when the lookup failed.
func (c *Client) Lookup(ctx context.Context, lat, lon float64) (Place, error) {
	q := url.Values{
		"format": {"jsonv2"},
		"lat":    {strconv.FormatFloat(lat, 'f', -1, 64)},
		"lon":    {strconv.FormatFloat(lon, 'f', -1, 64)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/reverse?"+q.Encode(), nil)
	if err != nil {
		return Place{}, err
	}
	req.Header.Set("User-Agent", "photostack") // Nominatim's usage policy requires one

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Place{}, err
	}
	defer resp.Body.Close() //nolint:errcheck // read-only
	if resp.StatusCode != http.StatusOK {
		return Place{}, fmt.Errorf("nominatim: %s", resp.Status)
	}

	var body struct {
		DisplayName string            `json:"display_name"`
		Address     map[string]string `json:"address"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return Place{}, fmt.Errorf("nominatim: %w", err)
	}
	if body.DisplayName == "" {
		return Place{Address: Unknown}, nil
	}
	return Place{Address: body.DisplayName, City: city(body.Address), Country: body.Address["country"]}, nil
}

// city picks the most specific settlement name Nominatim gives.
func city(addr map[string]string) string {
	for _, key := range []string{"city", "town", "village", "municipality", "county", "state_district", "state"} {
		if v := addr[key]; v != "" {
			return v
		}
	}
	return ""
}
