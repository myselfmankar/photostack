package media

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// "+18.6096+073.8229/" or "+18.6096+073.8229+560.1/" (ISO 6709, written by phones)
var iso6709 = regexp.MustCompile(`^([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)`)

// FFmpegAvailable reports whether ffmpeg and ffprobe are installed.
// Without them videos are still stored and playable, just without thumbnails or metadata.
var FFmpegAvailable = sync.OnceValue(func() bool {
	_, errProbe := exec.LookPath("ffprobe")
	_, errMpeg := exec.LookPath("ffmpeg")
	return errProbe == nil && errMpeg == nil
})

type probeOutput struct {
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		CodecType    string            `json:"codec_type"`
		Width        int               `json:"width"`
		Height       int               `json:"height"`
		Tags         map[string]string `json:"tags"`
		SideDataList []struct {
			Rotation *float64 `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
}

// ProbeVideo fills size, duration, date, camera and GPS of md using ffprobe.
func ProbeVideo(ctx context.Context, path string, md *Metadata) error {
	out, err := run(ctx, "ffprobe", "-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	if err != nil {
		return err
	}
	var info probeOutput
	if err := json.Unmarshal(out, &info); err != nil {
		return fmt.Errorf("parse ffprobe output: %w", err)
	}

	tags := make(map[string]string, len(info.Format.Tags))
	for k, v := range info.Format.Tags {
		tags[strings.ToLower(k)] = v
	}

	for _, s := range info.Streams {
		if s.CodecType != "video" {
			continue
		}
		w, h := s.Width, s.Height
		if r := rotation(s.SideDataList, s.Tags); r == 90 || r == 270 {
			w, h = h, w // phones record portrait as rotated landscape
		}
		md.Width, md.Height = ptr(w), ptr(h)
		break
	}

	if d, err := strconv.ParseFloat(info.Format.Duration, 64); err == nil {
		d = math.Round(d*100) / 100
		md.Duration = &d
	}
	md.DateTaken = parseVideoTime(first(tags, "com.apple.quicktime.creationdate", "creation_time"))
	md.CameraModel = ptr(tags["com.apple.quicktime.model"])
	md.Latitude, md.Longitude = ParseISO6709(first(tags, "com.apple.quicktime.location.iso6709", "location"))
	return nil
}

// VideoFrame returns one decoded frame as PNG (ffmpeg applies the rotation).
func VideoFrame(ctx context.Context, path string, atSeconds float64) ([]byte, error) {
	return run(ctx, "ffmpeg", "-v", "error", "-ss", fmt.Sprintf("%.2f", atSeconds), "-i", path,
		"-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-")
}

// ParseISO6709 reads "+18.6096+073.8229/" into latitude and longitude; nil if absent.
func ParseISO6709(s string) (lat, lon *float64) {
	m := iso6709.FindStringSubmatch(s)
	if m == nil {
		return nil, nil
	}
	la, err1 := strconv.ParseFloat(m[1], 64)
	lo, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil {
		return nil, nil
	}
	return &la, &lo
}

// parseVideoTime reads "2024-03-01T10:00:00.000000Z" (UTC) or an Apple date with an offset.
// Like EXIF dates, it's stored without a time zone.
func parseVideoTime(s string) *time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05-0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			naive := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
			return &naive
		}
	}
	return nil
}

func rotation(sideData []struct {
	Rotation *float64 `json:"rotation"`
}, tags map[string]string) int {
	for _, sd := range sideData {
		if sd.Rotation != nil {
			return abs(int(*sd.Rotation))
		}
	}
	r, _ := strconv.Atoi(tags["rotate"])
	return abs(r)
}

func first(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := m[k]; v != "" {
			return v
		}
	}
	return ""
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}
