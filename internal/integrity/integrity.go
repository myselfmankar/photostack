// Package integrity runs byte-level checks on uploaded files:
//
//   - RealType: what the file actually is, from its first bytes (not its extension)
//   - SHA256: exact content hash, so the same file is never stored twice
//   - TrailingBytes: data hidden after the image's end marker
//   - EditedWith: editing software named in EXIF (Photoshop, Lightroom, ...)
package integrity

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// File kinds returned by RealType and ExtensionType.
const (
	JPEG  = "jpeg"
	PNG   = "png"
	HEIF  = "heif"
	Video = "video"
)

var (
	jpegMagic = []byte{0xFF, 0xD8, 0xFF}
	pngMagic  = []byte("\x89PNG\r\n\x1a\n")
	webmMagic = []byte{0x1A, 0x45, 0xDF, 0xA3} // Matroska/WebM

	heifBrands = map[string]bool{"heic": true, "heix": true, "hevc": true, "hevx": true, "mif1": true, "msf1": true}

	extensionTypes = map[string]string{
		".jpg": JPEG, ".jpeg": JPEG, ".png": PNG, ".heic": HEIF, ".heif": HEIF,
		".mp4": Video, ".mov": Video, ".m4v": Video, ".webm": Video,
	}

	editors = []string{"photoshop", "lightroom", "gimp", "affinity", "pixelmator", "snapseed",
		"picsart", "paint.net", "pixlr", "canva", "luminar", "capture one"}
)

// RealType identifies a file from its first 16 bytes; "" if unknown.
func RealType(head []byte) string {
	switch {
	case bytes.HasPrefix(head, jpegMagic):
		return JPEG
	case bytes.HasPrefix(head, pngMagic):
		return PNG
	case len(head) >= 12 && string(head[4:8]) == "ftyp": // ISO media: HEIF photo or MP4/MOV video
		if heifBrands[string(head[8:12])] {
			return HEIF
		}
		return Video
	case bytes.HasPrefix(head, webmMagic):
		return Video
	}
	return ""
}

// ExtensionType is the kind of file the name's extension promises; "" if unsupported.
func ExtensionType(name string) string {
	return extensionTypes[strings.ToLower(filepath.Ext(name))]
}

// SHA256 is the hex SHA-256 digest of data.
func SHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SHA256File hashes a file in a streaming way, so large videos don't load into memory.
func SHA256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// TrailingBytes counts bytes after the end-of-image marker (JPEG FFD9 / PNG IEND); 0 for other formats.
// Some phones legitimately append data here, so it's reported, not rejected.
func TrailingBytes(data []byte) int64 {
	switch RealType(data[:min(len(data), 16)]) {
	case JPEG:
		if end := bytes.LastIndex(data, []byte{0xFF, 0xD9}); end != -1 {
			return int64(len(data) - (end + 2))
		}
	case PNG:
		if end := bytes.LastIndex(data, []byte("IEND")); end != -1 {
			return int64(max(len(data)-(end+8), 0)) // 4-byte type + 4-byte CRC
		}
	}
	return 0
}

// EditedWith returns the EXIF Software value if it names a known photo editor, else "".
func EditedWith(software string) string {
	lower := strings.ToLower(software)
	for _, editor := range editors {
		if strings.Contains(lower, editor) {
			return software
		}
	}
	return ""
}
