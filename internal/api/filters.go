package api

import (
	"context"
	"net/http"
)

func (s *server) mapData(w http.ResponseWriter, r *http.Request) {
	points, err := s.Store.MapPoints(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, points)
}

func (s *server) listCameras(w http.ResponseWriter, r *http.Request) {
	s.listStrings(w, r, s.Store.Cameras)
}

func (s *server) listLocations(w http.ResponseWriter, r *http.Request) {
	s.listStrings(w, r, s.Store.Locations)
}

func (s *server) listDates(w http.ResponseWriter, r *http.Request) {
	s.listStrings(w, r, s.Store.Dates)
}

func (s *server) listStrings(w http.ResponseWriter, r *http.Request, list func(context.Context) ([]string, error)) {
	values, err := list(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, values)
}
