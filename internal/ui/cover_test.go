package ui

import "testing"

func TestNormalizeImageURL(t *testing.T) {
	const root = "https://i0.hdslb.com/"
	for _, tc := range []struct {
		raw  string
		side int
		want string
	}{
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
