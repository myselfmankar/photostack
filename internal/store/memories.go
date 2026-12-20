package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/myselfmankar/photostack/internal/storage"
)

// --- On this day ------------------------------------------------------------------

// Memory is the photos from one earlier year taken around today's date.
type Memory struct {
	Year     int     `json:"year"`
	YearsAgo int     `json:"years_ago"`
	Images   []Image `json:"images"`
}

// Memories returns photos taken within window days of today's month and day in
// earlier years, grouped by year, most recent year first.
func (s *Store) Memories(ctx context.Context, today time.Time, window int) ([]Memory, error) {
	days := make([]string, 0, 2*window+1)
	for d := -window; d <= window; d++ {
		days = append(days, today.AddDate(0, 0, d).Format("01-02"))
	}
	images, err := s.queryImages(ctx, `WHERE status = 'completed'
		AND to_char(date_taken, 'MM-DD') = ANY($1) AND EXTRACT(YEAR FROM date_taken) < $2
		ORDER BY date_taken DESC, id`, days, today.Year())
	if err != nil {
		return nil, err
	}

	memories := []Memory{}
	for _, img := range images {
		year := img.DateTaken.Year()
		if len(memories) == 0 || memories[len(memories)-1].Year != year {
			memories = append(memories, Memory{Year: year, YearsAgo: today.Year() - year})
		}
		m := &memories[len(memories)-1]
		m.Images = append(m.Images, img)
	}
	for i := range memories { // oldest first within a year, like a story
		slices.Reverse(memories[i].Images)
	}
	return memories, nil
}

// --- Trips ----------------------------------------------------------------------

const (
	// tripGap splits trips: photos taken further apart than this belong to different trips.
	tripGap = 48 * time.Hour
	// tripMinPhotos is the fewest photos that make a trip.
	tripMinPhotos = 3
)

// Trip is an automatic album: a burst of photos taken close together in time,
// named after where they were taken. Trips are computed, never stored.
type Trip struct {
	ID         int64    `json:"id"` // the first photo's id, so it's stable while photos stay
	Name       string   `json:"name"`
	Places     []string `json:"places"`
	Country    *string  `json:"country"`
	Start      Time     `json:"start"`
	End        Time     `json:"end"`
	ImageCount int      `json:"image_count"`
	CoverURL   string   `json:"cover_url"`
	Images     []Image  `json:"images,omitempty"`

	imageIDs []int64
}

// TripPoint is one dated photo considered for trips.
type TripPoint struct {
	ID       int64
	Filename string
	Taken    time.Time
	City     string
	Country  string
}

// GroupTrips splits photos (sorted by time) wherever the gap between two
// photos exceeds tripGap, and keeps groups big enough to be a trip and with at
// least one known place. Trips come back newest first.
func GroupTrips(points []TripPoint) []Trip {
	var trips []Trip
	start := 0
	for i := 1; i <= len(points); i++ {
		if i < len(points) && points[i].Taken.Sub(points[i-1].Taken) <= tripGap {
			continue
		}
		if trip, ok := makeTrip(points[start:i]); ok {
			trips = append(trips, trip)
		}
		start = i
	}
	slices.Reverse(trips)
	return trips
}

func makeTrip(group []TripPoint) (Trip, bool) {
	if len(group) < tripMinPhotos {
		return Trip{}, false
	}
	// Places by how many photos were taken there, then by first visit.
	count := map[string]int{}
	var places []string
	countries := map[string]int{}
	for _, p := range group {
		if p.City != "" {
			if count[p.City] == 0 {
				places = append(places, p.City)
			}
			count[p.City]++
		}
		if p.Country != "" {
			countries[p.Country]++
		}
	}
	if len(places) == 0 {
		return Trip{}, false
	}
	slices.SortStableFunc(places, func(a, b string) int { return cmp.Compare(count[b], count[a]) })

	trip := Trip{
		ID:         group[0].ID,
		Name:       tripName(places),
		Places:     places,
		Start:      Time{group[0].Taken},
		End:        Time{group[len(group)-1].Taken},
		ImageCount: len(group),
		CoverURL:   storage.ThumbnailURL(group[0].Filename),
	}
	if len(countries) > 0 {
		top := ""
		for c, n := range countries {
			if top == "" || n > countries[top] || (n == countries[top] && c < top) {
				top = c
			}
		}
		trip.Country = &top
	}
	for _, p := range group {
		trip.imageIDs = append(trip.imageIDs, p.ID)
	}
	return trip, true
}

// tripName is "Goa", "Lisbon & Porto", or "Lisbon, Porto & 2 more".
func tripName(places []string) string {
	switch len(places) {
	case 1:
		return places[0]
	case 2:
		return places[0] + " & " + places[1]
	default:
		return fmt.Sprintf("%s & %d more", strings.Join(places[:2], ", "), len(places)-2)
	}
}

// Trips lists every trip in the library, newest first.
func (s *Store) Trips(ctx context.Context) ([]Trip, error) {
	rows, err := s.db.Query(ctx, `SELECT id, filename, date_taken, COALESCE(city, ''), COALESCE(country, '')
		FROM images WHERE status = 'completed' AND date_taken IS NOT NULL ORDER BY date_taken, id`)
	if err != nil {
		return nil, err
	}
	var points []TripPoint
	var p TripPoint
	if _, err := forEachRow(rows, []any{&p.ID, &p.Filename, &p.Taken, &p.City, &p.Country}, func() {
		points = append(points, p)
	}); err != nil {
		return nil, err
	}
	trips := GroupTrips(points)
	if trips == nil {
		trips = []Trip{}
	}
	return trips, nil
}

// Trip returns one trip with its photos, oldest first, or ErrNotFound.
func (s *Store) Trip(ctx context.Context, id int64) (*Trip, error) {
	trips, err := s.Trips(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range trips {
		if t.ID == id {
			t.Images, err = s.queryImages(ctx, "WHERE id = ANY($1) ORDER BY date_taken, id", t.imageIDs)
			return &t, err
		}
	}
	return nil, ErrNotFound
}
