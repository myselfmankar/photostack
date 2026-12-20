package media

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"testing"

	"golang.org/x/image/draw"

	"github.com/myselfmankar/photostack/internal/testutil"
)

func TestReadEXIF(t *testing.T) {
	data := testutil.JPEG(t, testutil.JPEGOptions{
		Camera: "Canon EOS R5",
		Taken:  "2024:03:01 10:30:00",
		Lat:    testutil.Ptr(15.5),
		Lon:    testutil.Ptr(-73.75),
	})
	var md Metadata
	if err := ReadEXIF(data, &md); err != nil {
		t.Fatal(err)
	}
	if md.CameraModel == nil || *md.CameraModel != "Canon EOS R5" {
		t.Errorf("camera = %v", md.CameraModel)
	}
	if md.DateTaken == nil || md.DateTaken.Format("2006-01-02 15:04:05") != "2024-03-01 10:30:00" {
		t.Errorf("date = %v", md.DateTaken)
	}
	if md.Latitude == nil || math.Abs(*md.Latitude-15.5) > 1e-4 {
		t.Errorf("latitude = %v", md.Latitude)
	}
	if md.Longitude == nil || math.Abs(*md.Longitude+73.75) > 1e-4 {
		t.Errorf("longitude = %v", md.Longitude)
	}
}

func TestReadEXIFMissing(t *testing.T) {
	var md Metadata
	if err := ReadEXIF(testutil.JPEG(t, testutil.JPEGOptions{}), &md); err != ErrNoEXIF {
		t.Fatalf("err = %v, want ErrNoEXIF", err)
	}
}

func TestShutter(t *testing.T) {
	for in, want := range map[float64]string{0: "", 0.002: "1/500 s", 0.5: "1/2 s", 2: "2 s", 1.5: "1.5 s"} {
		if got := Shutter(in); got != want {
			t.Errorf("Shutter(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestDHashSurvivesResizeAndReencode(t *testing.T) {
	src, err := jpeg.Decode(bytes.NewReader(testutil.JPEG(t, testutil.JPEGOptions{Width: 400, Height: 300, Pattern: true})))
	if err != nil {
		t.Fatal(err)
	}
	small := image.NewRGBA(image.Rect(0, 0, 200, 150))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 60}); err != nil {
		t.Fatal(err)
	}
	resaved, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}

	if a, b := DHash(src), DHash(resaved); a != b {
		t.Errorf("hash changed after resize: %s vs %s", a, b)
	}
	flat, _ := jpeg.Decode(bytes.NewReader(testutil.JPEG(t, testutil.JPEGOptions{})))
	if DHash(src) == DHash(flat) {
		t.Error("different images got the same hash")
	}
}

func TestParseISO6709(t *testing.T) {
	lat, lon := ParseISO6709("+18.6096+073.8229+560.1/")
	if lat == nil || *lat != 18.6096 || *lon != 73.8229 {
		t.Fatalf("got %v, %v", lat, lon)
	}
	if lat, _ := ParseISO6709("nowhere"); lat != nil {
		t.Fatal("expected nil")
	}
}

func TestParseVideoTime(t *testing.T) {
	got := parseVideoTime("2024-03-01T10:00:00.000000Z")
	if got == nil || got.Format("2006-01-02T15:04:05") != "2024-03-01T10:00:00" {
		t.Fatalf("got %v", got)
	}
}
