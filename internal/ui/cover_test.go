package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	"testing"
)

func TestNormalizeImageURL(t *testing.T) {
	const root = "https://i0.hdslb.com/"
	for _, tc := range []struct {
		raw  string
		side int
		want string
	}{
		{root + "a.jpg", 320, root + "a.jpg@320w.webp"},
		{"//i0.hdslb.com/a.jpg", 96, root + "a.jpg@128w_128h_1c.webp"},
		{"http://i0.hdslb.com/a.jpeg", 160, root + "a.jpeg@128w_128h_1c.webp"},
		{"https://I0.HDSLB.COM/a.PNG", 480, "https://I0.HDSLB.COM/a.PNG@480w.webp"},
		{root + "a.webp", 640, root + "a.webp@640w.webp"},
		{root + "a.jpg", 1200, root + "a.jpg@800w.webp"},
		{root + "a.jpg", 0, root + "a.jpg"},
		{"http://example.com/a.jpg", 640, "https://example.com/a.jpg"},
		{"//example.com/a.jpg", 640, "https://example.com/a.jpg"},
	} {
		if got := normalizeImageURL(tc.raw, tc.side); got != tc.want {
			t.Errorf("%q at %d: got %q, want %q", tc.raw, tc.side, got, tc.want)
		}
	}
	for _, raw := range []string{root + "a.gif", root + "a.GIF", root + "a.svg", root + "a.jpg@320w.jpg", root + "a.jpg?sig=x", root + "a.jpg#x", root + "a.jpg?", "https://fakehdslb.com/a.jpg", "https://i0.hdslb.com.example.org/a.jpg"} {
		if got := normalizeImageURL(raw, 640); got != raw {
			t.Errorf("%q became %q", raw, got)
		}
	}
}

func TestThumbnailWebPDecoder(t *testing.T) {
	// A 1x1 WebP. netimage uses the package-wide Go image registry.
	data, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	if err != nil {
		t.Fatal(err)
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil || format != "webp" || img.Bounds().Dx() != 1 {
		t.Fatal(format, err)
	}
}
