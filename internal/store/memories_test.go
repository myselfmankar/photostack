package store

import (
	"slices"
	"testing"
	"time"
)

func at(day int, hour int) time.Time {
	return time.Date(2024, 3, day, hour, 0, 0, 0, time.UTC)
}

func TestGroupTrips(t *testing.T) {
	points := []TripPoint{
		// Goa: three photos over two days.
		{ID: 1, Filename: "a.jpg", Taken: at(1, 10), City: "Calangute", Country: "India"},
		{ID: 2, Filename: "b.jpg", Taken: at(2, 9), City: "Calangute", Country: "India"},
		{ID: 3, Filename: "c.jpg", Taken: at(3, 8), City: "Panaji", Country: "India"},
		// Too few photos to be a trip.
		{ID: 4, Filename: "d.jpg", Taken: at(10, 10), City: "Pune", Country: "India"},
		{ID: 5, Filename: "e.jpg", Taken: at(10, 11), City: "Pune", Country: "India"},
		// No known place: not a trip.
		{ID: 6, Filename: "f.jpg", Taken: at(20, 10)},
		{ID: 7, Filename: "g.jpg", Taken: at(20, 11)},
		{ID: 8, Filename: "h.jpg", Taken: at(20, 12)},
	}
	trips := GroupTrips(points)
	if len(trips) != 1 {
		t.Fatalf("got %d trips, want 1: %+v", len(trips), trips)
	}
	trip := trips[0]
	if trip.ID != 1 || trip.ImageCount != 3 || trip.Name != "Calangute & Panaji" {
		t.Errorf("trip = %+v", trip)
	}
	if !slices.Equal(trip.Places, []string{"Calangute", "Panaji"}) || *trip.Country != "India" {
		t.Errorf("places = %v, country = %v", trip.Places, trip.Country)
	}
	if trip.CoverURL != "/uploads/thumbnails/a.webp" || !trip.End.Equal(at(3, 8)) {
		t.Errorf("cover %s, end %v", trip.CoverURL, trip.End)
	}
}

func TestGroupTripsNewestFirst(t *testing.T) {
	var points []TripPoint
	for i, day := range []int{1, 1, 1, 15, 15, 15} {
		points = append(points, TripPoint{ID: int64(i + 1), Taken: at(day, i), City: "X"})
	}
	trips := GroupTrips(points)
	if len(trips) != 2 || trips[0].ID != 4 || trips[1].ID != 1 {
		t.Fatalf("trips: %+v", trips)
	}
}

func TestTripName(t *testing.T) {
	for want, places := range map[string][]string{
		"Lisbon":                 {"Lisbon"},
		"Lisbon & Porto":         {"Lisbon", "Porto"},
		"Lisbon, Porto & 2 more": {"Lisbon", "Porto", "Sintra", "Faro"},
	} {
		if got := tripName(places); got != want {
			t.Errorf("tripName(%v) = %q, want %q", places, got, want)
		}
	}
}
