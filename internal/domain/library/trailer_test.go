package library

import (
	"strings"
	"testing"
)

func TestSafeTrailerURL(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"https://videos.example.org/t/42.mp4", "https://videos.example.org/t/42.mp4"},
		{"  https://example.org/a.m3u8  ", "https://example.org/a.m3u8"},
		{"", ""},
		{"http://example.org/a.mp4", ""},
		{"javascript:alert(1)", ""},
		{"data:text/html,<script>alert(1)</script>", ""},
		{"//example.org/a.mp4", ""},
		{"/relative/a.mp4", ""},
		{"https:///nohost", ""},
		{"https://user:pass@example.org/a.mp4", ""},
		{"HTTPS://example.org/a.mp4", "https://example.org/a.mp4"},
		{"https://example.org/" + strings.Repeat("a", 2100), ""},
	}
	for _, c := range cases {
		if got := SafeTrailerURL(c.in); got != c.want {
			t.Errorf("SafeTrailerURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
