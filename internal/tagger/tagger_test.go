package tagger

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestParseTags(t *testing.T) {
	got := ParseTags("Beach, Sunset , ,people.\n'beach', warm light")
	want := []string{"beach", "sunset", "people", "warm light"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	many := ParseTags("a,b,c,d,e,f,g,h,i,j,k,l")
	if len(many) != maxTags {
		t.Fatalf("got %d tags, want %d", len(many), maxTags)
	}
}

func TestTags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "key" {
			http.Error(w, "no key", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []any{
			map[string]any{"content": map[string]any{"parts": []any{map[string]string{"text": "Dog, park"}}}},
		}})
	}))
	defer srv.Close()

	c := New("key")
	c.BaseURL = srv.URL
	tags, err := c.Tags(context.Background(), []byte("webp"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tags, []string{"dog", "park"}) {
		t.Fatalf("got %q", tags)
	}
}
