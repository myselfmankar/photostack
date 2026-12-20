package storage

import "testing"

func TestSafeFilename(t *testing.T) {
	tests := map[string]string{
		"photo.jpg":              "photo.jpg",
		"../../etc/passwd.jpg":   "passwd.jpg",
		`C:\Users\me\IMG_1.HEIC`: "IMG_1.HEIC",
		"  spaced.png  ":         "spaced.png",
		"bad\x00name.jpg":        "badname.jpg",
	}
	for in, want := range tests {
		if got, ok := SafeFilename(in); !ok || got != want {
			t.Errorf("SafeFilename(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "   ", ".hidden.jpg", "dir/", string(make([]byte, 300))} {
		if got, ok := SafeFilename(bad); ok {
			t.Errorf("SafeFilename(%q) = %q, want rejected", bad, got)
		}
	}
}

func TestUniqueFilename(t *testing.T) {
	taken := map[string]bool{"a.jpg": true, "a (2).jpg": true}
	if got := UniqueFilename("a.jpg", func(n string) bool { return taken[n] }); got != "a (3).jpg" {
		t.Fatalf("got %q", got)
	}
	if got := UniqueFilename("b.jpg", func(n string) bool { return taken[n] }); got != "b.jpg" {
		t.Fatalf("got %q", got)
	}
}

func TestURLs(t *testing.T) {
	if got := ThumbnailURL("IMG 1.heic"); got != "/uploads/thumbnails/IMG 1.webp" {
		t.Errorf("thumbnail: %s", got)
	}
	if got := DisplayURL("IMG.HEIC"); got != "/uploads/previews/IMG.webp" {
		t.Errorf("heic display: %s", got)
	}
	if got := DisplayURL("a.jpg"); got != "/uploads/a.jpg" {
		t.Errorf("jpeg display: %s", got)
	}
}

func TestKinds(t *testing.T) {
	if !IsSupported("a.JPEG") || !IsSupported("clip.mov") || IsSupported("a.gif") {
		t.Error("IsSupported")
	}
	if !IsVideo("a.webm") || IsVideo("a.png") {
		t.Error("IsVideo")
	}
}
