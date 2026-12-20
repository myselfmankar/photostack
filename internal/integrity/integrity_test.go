package integrity

import "testing"

func TestRealType(t *testing.T) {
	tests := map[string]struct {
		head []byte
		want string
	}{
		"jpeg":      {[]byte{0xFF, 0xD8, 0xFF, 0xE0}, JPEG},
		"png":       {[]byte("\x89PNG\r\n\x1a\n...."), PNG},
		"heic":      {[]byte("\x00\x00\x00\x18ftypheic"), HEIF},
		"mp4":       {[]byte("\x00\x00\x00\x18ftypisom"), Video},
		"webm":      {[]byte{0x1A, 0x45, 0xDF, 0xA3, 0, 0}, Video},
		"text":      {[]byte("hello world"), ""},
		"too short": {[]byte{0xFF}, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := RealType(tt.head); got != tt.want {
				t.Errorf("RealType = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExtensionType(t *testing.T) {
	if ExtensionType("IMG_1.JPG") != JPEG || ExtensionType("a.mov") != Video || ExtensionType("a.gif") != "" {
		t.Fatal("wrong extension mapping")
	}
}

func TestTrailingBytes(t *testing.T) {
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 0xFF, 0xD9}
	if n := TrailingBytes(jpeg); n != 0 {
		t.Errorf("clean jpeg: %d", n)
	}
	if n := TrailingBytes(append(jpeg, "secret"...)); n != 6 {
		t.Errorf("jpeg with payload: %d, want 6", n)
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), "IEND\xAE\x42\x60\x82hidden"...)
	if n := TrailingBytes(png); n != 6 {
		t.Errorf("png with payload: %d, want 6", n)
	}
}

func TestEditedWith(t *testing.T) {
	if EditedWith("Adobe Photoshop 25.0") != "Adobe Photoshop 25.0" {
		t.Error("photoshop not detected")
	}
	if EditedWith("iOS 17.2") != "" {
		t.Error("phone firmware flagged as an editor")
	}
}

func TestSHA256(t *testing.T) {
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := SHA256([]byte("abc")); got != want {
		t.Fatalf("SHA256(abc) = %s", got)
	}
}
