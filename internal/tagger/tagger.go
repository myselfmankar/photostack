// Package tagger asks Google Gemini for a few descriptive tags per photo.
//
// It's optional: off unless GEMINI_API_KEY is set. Only the small WebP
// thumbnail is sent, and tagging runs after a photo is saved, so it can
// never break indexing.
package tagger

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	model   = "gemini-2.5-flash"
	maxTags = 10
	prompt  = "List up to 10 short tags describing this photo: objects, scene, activity, mood. " +
		"Reply with a comma-separated list only, e.g. 'beach, sunset, people, warm light'."
	defaultBaseURL = "https://generativelanguage.googleapis.com/v1beta"
)

// Client calls the Gemini API.
type Client struct {
	APIKey  string
	BaseURL string
	HTTP    *http.Client
}

// New returns a Client using apiKey.
func New(apiKey string) *Client {
	return &Client{APIKey: apiKey, BaseURL: defaultBaseURL, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

type part struct {
	Text       string      `json:"text,omitempty"`
	InlineData *inlineData `json:"inline_data,omitempty"`
}

type inlineData struct {
	MimeType string `json:"mime_type"`
	Data     string `json:"data"`
}

type content struct {
	Parts []part `json:"parts"`
}

// Tags suggests tags for a WebP image.
func (c *Client) Tags(ctx context.Context, webp []byte) ([]string, error) {
	body, err := json.Marshal(map[string][]content{"contents": {{Parts: []part{
		{InlineData: &inlineData{MimeType: "image/webp", Data: base64.StdEncoding.EncodeToString(webp)}},
		{Text: prompt},
	}}}})
	if err != nil {
		return nil, err
	}
	url := fmt.Sprintf("%s/models/%s:generateContent", c.BaseURL, model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.APIKey)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // read-only
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gemini: %s", resp.Status)
	}

	var out struct {
		Candidates []struct {
			Content content `json:"content"`
		} `json:"candidates"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("gemini: %w", err)
	}
	var text strings.Builder
	for _, cand := range out.Candidates {
		for _, p := range cand.Content.Parts {
			text.WriteString(p.Text)
		}
	}
	return ParseTags(text.String()), nil
}

// ParseTags turns "Beach, Sunset , ,people." into [beach sunset people]: trimmed,
// lowercased, deduplicated and capped.
func ParseTags(text string) []string {
	tags := []string{}
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\n", ","), ",") {
		tag := strings.ToLower(strings.Trim(raw, " .'\""))
		if tag != "" && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	if len(tags) > maxTags {
		tags = tags[:maxTags]
	}
	return tags
}
