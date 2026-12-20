package geocode

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("lat") != "15.5" || r.Header.Get("User-Agent") == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"display_name": "Baga Rd, Calangute, North Goa, Goa, India",
			"address": {"road": "Baga Rd", "village": "Calangute", "state": "Goa", "country": "India"}}`))
	}))
	defer srv.Close()

	c := New()
	c.BaseURL = srv.URL
	got, err := c.Lookup(context.Background(), 15.5, 73.8)
	if err != nil {
		t.Fatal(err)
	}
	want := Place{Address: "Baga Rd, Calangute, North Goa, Goa, India", City: "Calangute", Country: "India"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestLookupNothingThere(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"error": "Unable to geocode"}`))
	}))
	defer srv.Close()

	c := New()
	c.BaseURL = srv.URL
	got, err := c.Lookup(context.Background(), 0, 0)
	if err != nil || got.Address != Unknown {
		t.Fatalf("got %+v, %v", got, err)
	}
}
