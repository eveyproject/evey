package grpcapi

import (
	"testing"

	"github.com/eveyproject/evey/internal/domain/library"
)

// A stored link is filtered again on the way out: a client opens it, so only
// an https URL may reach it, whatever wrote the row.
func TestTrailerToProto_URLOnlyHTTPS(t *testing.T) {
	if got := trailerToProto(library.Trailer{URL: "https://videos.example.org/t.mp4"}).GetUrl(); got != "https://videos.example.org/t.mp4" {
		t.Errorf("https link dropped: %q", got)
	}
	for _, bad := range []string{"javascript:alert(1)", "http://example.org/t.mp4", "data:video/mp4;base64,AAAA"} {
		if got := trailerToProto(library.Trailer{URL: bad}).GetUrl(); got != "" {
			t.Errorf("%q reached the client as %q", bad, got)
		}
	}
}
