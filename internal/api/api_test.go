package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/myselfmankar/photostack/internal/api"
	"github.com/myselfmankar/photostack/internal/indexer"
	"github.com/myselfmankar/photostack/internal/storage"
	"github.com/myselfmankar/photostack/internal/store"
	"github.com/myselfmankar/photostack/internal/testutil"
	"github.com/myselfmankar/photostack/internal/thumbnail"
)

func TestMain(m *testing.M) {
	if err := thumbnail.Startup(); err != nil {
		panic(err)
	}
	code := m.Run()
	thumbnail.Shutdown()
	os.Exit(code)
}

// app is a running server with an empty database and uploads folder.
type app struct {
	t     *testing.T
	url   string
	files *storage.Storage
	store *store.Store
}

func newApp(t *testing.T, demoMode bool) *app {
	return newAppWithFrontend(t, demoMode, "")
}

func newAppWithFrontend(t *testing.T, demoMode bool, staticDir string) *app {
	t.Helper()
	pool := testutil.Database(t)
	files, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := store.New(pool)
	ix := indexer.New(st, files, nil, nil, log)
	ctx, cancel := context.WithCancel(context.Background())
	ix.Start(ctx, 2)
	srv := httptest.NewServer(api.New(api.Config{Store: st, Files: files, Indexer: ix, DemoMode: demoMode, StaticDir: staticDir, Log: log}))
	t.Cleanup(func() {
		srv.Close()
		cancel()
		ix.Wait()
	})
	return &app{t: t, url: srv.URL, files: files, store: st}
}

// do sends a request with an optional JSON body and decodes a JSON response into out.
func (a *app) do(method, path string, body, out any) int {
	a.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, a.url+path, r)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			a.t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func (a *app) upload(name string, data []byte, out any) int {
	a.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	resp, err := http.Post(a.url+"/api/v1/images", mw.FormDataContentType(), &body)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

type image struct {
	ID          int64    `json:"id"`
	Filename    string   `json:"filename"`
	Status      string   `json:"status"`
	IsFavorite  bool     `json:"is_favorite"`
	Width       *int     `json:"width"`
	DateTaken   *string  `json:"date_taken"`
	UploadDate  string   `json:"upload_date"`
	CameraModel *string  `json:"camera_model"`
	Latitude    *float64 `json:"latitude"`
	SHA256      *string  `json:"sha256"`
	Thumbnail   string   `json:"thumbnail_url"`
	FullURL     string   `json:"full_url"`
	Tags        []any    `json:"tags"`
	Albums      []struct {
		ID int64 `json:"id"`
	} `json:"albums"`
}

// uploadIndexed uploads a photo and waits for the background indexer to finish it.
func (a *app) uploadIndexed(name string, data []byte) image {
	a.t.Helper()
	var img image
	if code := a.upload(name, data, &img); code != http.StatusCreated {
		a.t.Fatalf("upload %s: status %d", name, code)
	}
	deadline := time.Now().Add(15 * time.Second)
	for img.Status == "processing" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		a.do("GET", fmt.Sprintf("/api/v1/images/%d", img.ID), nil, &img)
	}
	if img.Status != "completed" {
		a.t.Fatalf("%s: status %q after indexing", name, img.Status)
	}
	return img
}

func TestUploadIndexesPhoto(t *testing.T) {
	a := newApp(t, false)
	img := a.uploadIndexed("beach.jpg", testutil.JPEG(t, testutil.JPEGOptions{
		Camera: "Pixel 8", Taken: "2024:03:01 10:30:00", Lat: testutil.Ptr(15.5), Lon: testutil.Ptr(73.8),
	}))

	if img.Width == nil || *img.Width != 64 {
		t.Errorf("width = %v", img.Width)
	}
	if img.CameraModel == nil || *img.CameraModel != "Pixel 8" {
		t.Errorf("camera = %v", img.CameraModel)
	}
	if img.DateTaken == nil || *img.DateTaken != "2024-03-01T10:30:00" {
		t.Errorf("date_taken = %v", img.DateTaken)
	}
	if img.Latitude == nil || img.SHA256 == nil || img.Tags == nil || img.Albums == nil {
		t.Errorf("missing fields: %+v", img)
	}
	if _, err := time.Parse("2006-01-02T15:04:05.999999", img.UploadDate); err != nil {
		t.Errorf("upload_date %q: %v", img.UploadDate, err)
	}
	if img.Thumbnail != "/uploads/thumbnails/beach.webp" || img.FullURL != "/uploads/beach.jpg" {
		t.Errorf("urls: %s %s", img.Thumbnail, img.FullURL)
	}
	if _, err := os.Stat(a.files.ThumbnailPath("beach.jpg")); err != nil {
		t.Errorf("thumbnail not written: %v", err)
	}

	resp, err := http.Get(a.url + img.Thumbnail)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("serve thumbnail: %v %v", err, resp)
	}
	_ = resp.Body.Close()
}

func TestUploadRejectsBadFiles(t *testing.T) {
	a := newApp(t, false)
	jpeg := testutil.JPEG(t, testutil.JPEGOptions{})
	tests := []struct {
		name string
		data []byte
		want int
	}{
		{"notes.txt", []byte("hello"), http.StatusBadRequest},                   // unsupported extension
		{"clip.mp4", []byte("\x00\x00\x00\x18ftypisom"), http.StatusBadRequest}, // videos are out of scope
		{"fake.jpg", []byte("not really a jpeg"), http.StatusBadRequest},        // contents don't match
		{"photo.png", jpeg, http.StatusBadRequest},                              // jpeg named .png
		{".hidden.jpg", jpeg, http.StatusBadRequest},                            // unsafe name
	}
	for _, tt := range tests {
		var body struct{ Detail string }
		if got := a.upload(tt.name, tt.data, &body); got != tt.want || body.Detail == "" {
			t.Errorf("%s: status %d (%q), want %d", tt.name, got, body.Detail, tt.want)
		}
	}
}

func TestUploadDuplicates(t *testing.T) {
	a := newApp(t, false)
	data := testutil.JPEG(t, testutil.JPEGOptions{Color: color.RGBA{R: 10}})
	first := a.uploadIndexed("a.jpg", data)

	var again image
	if code := a.upload("a.jpg", data, &again); code != http.StatusCreated || again.ID != first.ID {
		t.Errorf("same file, same name: %d, id %d", code, again.ID)
	}
	var conflict struct{ Detail string }
	if code := a.upload("b.jpg", data, &conflict); code != http.StatusConflict || !strings.Contains(conflict.Detail, "a.jpg") {
		t.Errorf("same file, other name: %d %q", code, conflict.Detail)
	}
	other := a.uploadIndexed("a.jpg", testutil.JPEG(t, testutil.JPEGOptions{Color: color.RGBA{B: 200}}))
	if other.Filename != "a (2).jpg" {
		t.Errorf("different file, same name stored as %q", other.Filename)
	}
}

func TestListFavoriteDelete(t *testing.T) {
	a := newApp(t, false)
	old := a.uploadIndexed("old.jpg", testutil.JPEG(t, testutil.JPEGOptions{Taken: "2020:01:01 00:00:00", Camera: "Canon"}))
	recent := a.uploadIndexed("new.jpg", testutil.JPEG(t, testutil.JPEGOptions{Taken: "2024:06:01 00:00:00", Color: color.RGBA{G: 90}}))
	undated := a.uploadIndexed("none.jpg", testutil.JPEG(t, testutil.JPEGOptions{Color: color.RGBA{B: 90}}))

	var list []image
	a.do("GET", "/api/v1/images?sort_by=date_taken", nil, &list)
	if len(list) != 3 || list[0].ID != recent.ID || list[1].ID != old.ID || list[2].ID != undated.ID {
		t.Errorf("date_taken order wrong: %+v", list)
	}
	a.do("GET", "/api/v1/images?camera_model=can", nil, &list)
	if len(list) != 1 || list[0].ID != old.ID {
		t.Errorf("camera filter: %+v", list)
	}
	a.do("GET", "/api/v1/images?date=2024-06", nil, &list)
	if len(list) != 1 || list[0].ID != recent.ID {
		t.Errorf("date filter: %+v", list)
	}
	a.do("GET", "/api/v1/images?issue=no_date", nil, &list)
	if len(list) != 1 || list[0].ID != undated.ID {
		t.Errorf("issue filter: %+v", list)
	}
	a.do("GET", "/api/v1/images?limit=1&skip=1&sort_by=filename", nil, &list)
	if len(list) != 1 || list[0].Filename != "none.jpg" {
		t.Errorf("paging: %+v", list)
	}

	var fav image
	a.do("POST", fmt.Sprintf("/api/v1/images/%d/favorite", old.ID), nil, &fav)
	if !fav.IsFavorite {
		t.Error("favorite not set")
	}
	a.do("GET", "/api/v1/images?is_favorite=true", nil, &list)
	if len(list) != 1 {
		t.Errorf("favorites: %d", len(list))
	}

	if code := a.do("DELETE", fmt.Sprintf("/api/v1/images/%d", old.ID), nil, nil); code != http.StatusNoContent {
		t.Errorf("delete: %d", code)
	}
	if _, err := os.Stat(a.files.OriginalPath("old.jpg")); !os.IsNotExist(err) {
		t.Error("file not deleted")
	}
	if code := a.do("GET", fmt.Sprintf("/api/v1/images/%d", old.ID), nil, nil); code != http.StatusNotFound {
		t.Errorf("get deleted: %d", code)
	}
	if code := a.do("POST", "/api/v1/batch/images/delete", []int64{recent.ID, undated.ID}, nil); code != http.StatusNoContent {
		t.Errorf("batch delete: %d", code)
	}
	if code := a.do("POST", "/api/v1/batch/images/delete", []int64{999}, nil); code != http.StatusNotFound {
		t.Errorf("batch delete missing: %d", code)
	}
}

func TestAlbumsAndMonths(t *testing.T) {
	a := newApp(t, false)
	p1 := a.uploadIndexed("p1.jpg", testutil.JPEG(t, testutil.JPEGOptions{Taken: "2024:03:05 00:00:00"}))
	p2 := a.uploadIndexed("p2.jpg", testutil.JPEG(t, testutil.JPEGOptions{Taken: "2024:03:01 00:00:00", Color: color.RGBA{R: 50}}))

	var album struct {
		ID          int64   `json:"id"`
		Name        string  `json:"name"`
		Description *string `json:"description"`
		Images      []image `json:"images"`
	}
	if code := a.do("POST", "/api/v1/albums", map[string]string{"name": "  Trip  "}, &album); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	if album.Name != "Trip" || album.Images == nil {
		t.Errorf("created: %+v", album)
	}
	if code := a.do("POST", "/api/v1/albums", map[string]string{"name": " "}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("blank name: %d", code)
	}

	a.do("POST", fmt.Sprintf("/api/v1/albums/%d/images", album.ID), []int64{p1.ID, p2.ID, p1.ID, 999}, &album)
	if len(album.Images) != 2 || album.Images[0].ID != p2.ID {
		t.Errorf("add images (oldest first): %+v", album.Images)
	}
	var img image
	a.do("GET", fmt.Sprintf("/api/v1/images/%d", p1.ID), nil, &img)
	if len(img.Albums) != 1 || img.Albums[0].ID != album.ID {
		t.Errorf("image albums: %+v", img.Albums)
	}

	var summaries []struct {
		ImageCount int     `json:"image_count"`
		CoverURL   *string `json:"cover_url"`
	}
	a.do("GET", "/api/v1/albums", nil, &summaries)
	if len(summaries) != 1 || summaries[0].ImageCount != 2 || *summaries[0].CoverURL != "/uploads/thumbnails/p2.webp" {
		t.Errorf("summaries: %+v", summaries)
	}

	a.do("PATCH", fmt.Sprintf("/api/v1/albums/%d", album.ID), map[string]any{"description": "Goa"}, &album)
	if album.Name != "Trip" || album.Description == nil || *album.Description != "Goa" {
		t.Errorf("patch description: %+v", album)
	}
	a.do("PATCH", fmt.Sprintf("/api/v1/albums/%d", album.ID), map[string]any{"name": "Goa trip", "description": nil}, &album)
	if album.Name != "Goa trip" || album.Description != nil {
		t.Errorf("patch name, clear description: %+v", album)
	}

	a.do("POST", fmt.Sprintf("/api/v1/albums/%d/images/remove", album.ID), []int64{p2.ID}, &album)
	if len(album.Images) != 1 {
		t.Errorf("remove: %d images", len(album.Images))
	}

	var months []struct {
		Year, Month, ImageCount int
		MonthName               string `json:"month_name"`
	}
	a.do("GET", "/api/v1/albums/months", nil, &months)
	if len(months) != 1 || months[0].Year != 2024 || months[0].MonthName != "March" {
		t.Errorf("months: %+v", months)
	}
	var monthImages []image
	a.do("GET", "/api/v1/albums/months/2024/3", nil, &monthImages)
	if len(monthImages) != 2 {
		t.Errorf("month images: %d", len(monthImages))
	}

	if code := a.do("DELETE", fmt.Sprintf("/api/v1/albums/%d", album.ID), nil, nil); code != http.StatusNoContent {
		t.Errorf("delete album: %d", code)
	}
	if code := a.do("GET", fmt.Sprintf("/api/v1/images/%d", p1.ID), nil, nil); code != http.StatusOK {
		t.Error("deleting an album deleted its photo")
	}
	if code := a.do("GET", fmt.Sprintf("/api/v1/albums/%d", album.ID), nil, nil); code != http.StatusNotFound {
		t.Errorf("deleted album: %d", code)
	}
}

func TestSearchMapFiltersDuplicates(t *testing.T) {
	a := newApp(t, false)
	big := testutil.JPEG(t, testutil.JPEGOptions{Width: 400, Height: 300, Pattern: true, Camera: "Nikon Z6",
		Lat: testutil.Ptr(18.5), Lon: testutil.Ptr(73.8), Taken: "2023:12:24 08:00:00"})
	small := testutil.JPEG(t, testutil.JPEGOptions{Width: 200, Height: 150, Pattern: true})
	orig := a.uploadIndexed("sunrise.jpg", big)
	a.uploadIndexed("sunrise-small.jpg", small)

	var results []image
	a.do("GET", "/api/v1/search?q=photos+of+nikon+sunrise", nil, &results)
	if len(results) != 1 || results[0].ID != orig.ID {
		t.Errorf("search: %+v", results)
	}
	a.do("GET", "/api/v1/search?q=the", nil, &results)
	if len(results) != 0 {
		t.Errorf("stop words only: %d results", len(results))
	}

	var points []map[string]any
	a.do("GET", "/api/v1/map/data", nil, &points)
	if len(points) != 1 || points[0]["thumbnail_url"] != "/uploads/thumbnails/sunrise.webp" {
		t.Errorf("map: %+v", points)
	}

	var cameras, dates []string
	a.do("GET", "/api/v1/filters/cameras", nil, &cameras)
	a.do("GET", "/api/v1/filters/dates", nil, &dates)
	if len(cameras) != 1 || cameras[0] != "Nikon Z6" || len(dates) != 1 || dates[0] != "2023-12" {
		t.Errorf("filters: %v %v", cameras, dates)
	}

	var groups [][]image
	a.do("GET", "/api/v1/duplicates", nil, &groups)
	if len(groups) != 1 || len(groups[0]) != 2 || groups[0][0].ID != orig.ID {
		t.Errorf("duplicates: %+v", groups)
	}

	var health struct {
		Photos     int            `json:"photos"`
		Issues     map[string]int `json:"issues"`
		Duplicates struct {
			Copies int `json:"copies"`
		} `json:"duplicates"`
		Storage struct {
			Thumbnails int64 `json:"thumbnails"`
		} `json:"storage"`
	}
	a.do("GET", "/api/v1/library", nil, &health)
	if health.Photos != 2 || health.Issues["no_location"] != 1 || health.Duplicates.Copies != 1 || health.Storage.Thumbnails == 0 {
		t.Errorf("health: %+v", health)
	}

	var queued map[string]int
	if code := a.do("POST", "/api/v1/library/reindex?issue=failed", nil, &queued); code != http.StatusAccepted || queued["queued"] != 0 {
		t.Errorf("reindex: %d %v", code, queued)
	}
	if code := a.do("POST", "/api/v1/library/reindex?issue=bogus", nil, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("reindex bad issue: %d", code)
	}
}

func TestDemoModeIsReadOnly(t *testing.T) {
	a := newApp(t, true)
	var cfg map[string]bool
	a.do("GET", "/api/v1/config", nil, &cfg)
	if !cfg["demo_mode"] {
		t.Error("config doesn't report demo mode")
	}
	if code := a.do("GET", "/api/v1/images", nil, nil); code != http.StatusOK {
		t.Errorf("read: %d", code)
	}
	if code := a.upload("a.jpg", testutil.JPEG(t, testutil.JPEGOptions{}), nil); code != http.StatusForbidden {
		t.Errorf("upload: %d", code)
	}
	if code := a.do("POST", "/api/v1/albums", map[string]string{"name": "x"}, nil); code != http.StatusForbidden {
		t.Errorf("create album: %d", code)
	}
}

func TestUnknownAPIRoute(t *testing.T) {
	a := newApp(t, false)
	if code := a.do("GET", "/api/v1/nope", nil, nil); code != http.StatusNotFound {
		t.Errorf("status %d", code)
	}
}

func TestServesFrontend(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/index.html", []byte("<html>app</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/robots.txt", []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newAppWithFrontend(t, false, dir)

	for path, want := range map[string]string{"/": "app", "/albums/3": "app", "/robots.txt": "ok"} {
		resp, err := http.Get(a.url + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !strings.Contains(string(body), want) {
			t.Errorf("GET %s = %q, want %q", path, body, want)
		}
	}
	if code := a.do("GET", "/api/v1/nope", nil, nil); code != http.StatusNotFound {
		t.Errorf("unknown API route with frontend: %d", code)
	}
}

func TestMemoriesAndTrips(t *testing.T) {
	a := newApp(t, false)
	// A trip to Goa in March 2023: three photos within two days.
	var goa []image
	for i, taken := range []string{"2023:03:10 09:00:00", "2023:03:10 18:00:00", "2023:03:11 12:00:00"} {
		goa = append(goa, a.uploadIndexed(fmt.Sprintf("goa-%d.jpg", i), testutil.JPEG(t, testutil.JPEGOptions{
			Taken: taken, Color: color.RGBA{R: uint8(40 * i)}, Lat: testutil.Ptr(15.5), Lon: testutil.Ptr(73.8),
		})))
	}
	// A single photo a year earlier: a memory, but not a trip.
	older := a.uploadIndexed("pune.jpg", testutil.JPEG(t, testutil.JPEGOptions{Taken: "2022:03:12 10:00:00", Color: color.RGBA{B: 200}}))
	for _, img := range goa {
		if err := a.store.SetAddress(context.Background(), img.ID, "Baga, Goa, India", "Calangute", "India"); err != nil {
			t.Fatal(err)
		}
	}

	var memories []struct {
		Year     int     `json:"year"`
		YearsAgo int     `json:"years_ago"`
		Images   []image `json:"images"`
	}
	a.do("GET", "/api/v1/memories?date=2025-03-11", nil, &memories)
	if len(memories) != 2 || memories[0].Year != 2023 || memories[0].YearsAgo != 2 || len(memories[0].Images) != 3 {
		t.Fatalf("memories: %+v", memories)
	}
	if memories[0].Images[0].ID != goa[0].ID || memories[1].Images[0].ID != older.ID {
		t.Errorf("memory order: %+v", memories)
	}
	a.do("GET", "/api/v1/memories?date=2025-08-01", nil, &memories)
	if len(memories) != 0 {
		t.Errorf("no photos near August, got %+v", memories)
	}
	if code := a.do("GET", "/api/v1/memories?date=March", nil, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("bad date: %d", code)
	}

	type trip struct {
		ID         int64    `json:"id"`
		Name       string   `json:"name"`
		Places     []string `json:"places"`
		Country    *string  `json:"country"`
		Start      string   `json:"start"`
		ImageCount int      `json:"image_count"`
		Images     []image  `json:"images"`
	}
	var trips []trip
	a.do("GET", "/api/v1/trips", nil, &trips)
	if len(trips) != 1 || trips[0].Name != "Calangute" || trips[0].ImageCount != 3 || trips[0].Images != nil {
		t.Fatalf("trips: %+v", trips)
	}
	if trips[0].Start != "2023-03-10T09:00:00" || *trips[0].Country != "India" {
		t.Errorf("trip details: %+v", trips[0])
	}

	var one trip
	if code := a.do("GET", fmt.Sprintf("/api/v1/trips/%d", trips[0].ID), nil, &one); code != http.StatusOK || len(one.Images) != 3 {
		t.Fatalf("trip detail: %d %+v", code, one)
	}
	if code := a.do("GET", "/api/v1/trips/999999", nil, nil); code != http.StatusNotFound {
		t.Errorf("missing trip: %d", code)
	}
}
