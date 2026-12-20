package api

import (
	"net/http"
	"time"
)

// memoriesWindow is how many days either side of today count as "on this day".
const memoriesWindow = 3

// memories lists photos from this date in earlier years.
// ?date=YYYY-MM-DD picks another day (the browser sends its own local date).
func (s *server) memories(w http.ResponseWriter, r *http.Request) {
	today := time.Now()
	if raw := r.URL.Query().Get("date"); raw != "" {
		d, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "date must be YYYY-MM-DD")
			return
		}
		today = d
	}
	memories, err := s.Store.Memories(r.Context(), today, memoriesWindow)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, memories)
}

func (s *server) listTrips(w http.ResponseWriter, r *http.Request) {
	trips, err := s.Store.Trips(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, trips)
}

func (s *server) getTrip(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	trip, err := s.Store.Trip(r.Context(), id)
	if err != nil {
		s.fail(w, r, err, "Trip not found")
		return
	}
	writeJSON(w, http.StatusOK, trip)
}
