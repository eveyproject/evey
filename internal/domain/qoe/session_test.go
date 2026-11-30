package qoe

import (
	"strings"
	"testing"
)

func TestValidFatalCode(t *testing.T) {
	for _, ok := range []string{"hls:fragLoadError", "hls:http_404", "media:3", "ERROR_CODE_IO_BAD_HTTP_STATUS", "native_error", strings.Repeat("a", MaxFatalCodeLen)} {
		if !ValidFatalCode(ok) {
			t.Errorf("ValidFatalCode(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{"", strings.Repeat("a", MaxFatalCodeLen+1), "hls fatal", "https://host/a", "/media/film.mkv", "user@example", "é"} {
		if ValidFatalCode(bad) {
			t.Errorf("ValidFatalCode(%q) = true, want false", bad)
		}
	}
}

func TestMarkKindValid(t *testing.T) {
	for _, k := range []MarkKind{MarkStartup, MarkStall, MarkFatal} {
		if !k.Valid() {
			t.Errorf("%q not valid", k)
		}
	}
	if MarkKind("other").Valid() {
		t.Error("unknown kind valid")
	}
}
