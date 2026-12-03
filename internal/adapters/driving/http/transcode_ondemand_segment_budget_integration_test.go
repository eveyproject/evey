package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"

	mkvgoadapter "github.com/eveyproject/evey/internal/adapters/driven/mkvgo"
	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
)

// TestOnDemandSegmentBudgetIntegration cuts one real file through the mkvgo
// packager at three stored bitrates and reads the grid each plan lists: a light
// file keeps 6 s segments and the plan it had before the byte budget (same
// SourceID, so a URL of its old playlist is still served, no 410), a heavier
// one gets shorter segments under a new SourceID. Opt-in:
//
//	EVEY_TRANSCODE_ITEST=1 go test ./internal/adapters/driving/http/ -run SegmentBudgetIntegration -v
func TestOnDemandSegmentBudgetIntegration(t *testing.T) {
	if os.Getenv("EVEY_TRANSCODE_ITEST") != "1" {
		t.Skip("integration test: set EVEY_TRANSCODE_ITEST=1 (use `make transcode-itest`)")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not in PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// 30 s with a keyframe every second, on the second.
	src := filepath.Join(t.TempDir(), "movie.mkv")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "30",
		"-c:v", "libx264", "-g", "24", "-keyint_min", "24", "-sc_threshold", "0", "-bf", "0", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k",
		src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg source generation failed: %v\n%s", err, out)
	}
	streams := keyframesEvery(1000, 30_000)

	pkg := mkvgoadapter.NewOnDemandPackager()
	defer pkg.Close()
	h := &hlsVODServe{onDemand: pkg}
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	// The plan every file had before the byte budget.
	before, err := pkg.Plan(ctx, src, apptranscoding.OnDemandOptions{SegmentMs: onDemandSegmentMs, URLPrefix: onDemandPrefix})
	if err != nil {
		t.Fatalf("reference plan: %v", err)
	}

	item := func(bps int64) *domainlibrary.MediaItem {
		return &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: src, Bitrate: bps, Duration: durMs(30_000)}}
	}
	cases := []struct {
		name     string
		bps      int64
		segments int
		seconds  float64
		samePlan bool
	}{
		{"light file", 8_000_000, 5, 6, true},
		{"26 Mb/s", 26_272_080, 6, 5, false}, // target 4372 ms, cut at the next keyframe
		{"63 Mb/s", 63_227_623, 15, 2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := h.buildPlanWith(req, "m1", item(tc.bps), streams, nil)
			if err != nil {
				t.Fatalf("plan: %v", err)
			}
			if got := plan.NumSegments(); got != tc.segments {
				t.Errorf("segments: %d, want %d", got, tc.segments)
			}
			pl, _, err := plan.Resource(ctx, "playlist.m3u8")
			if err != nil {
				t.Fatalf("playlist: %v", err)
			}
			for ln := range strings.SplitSeq(string(pl), "\n") {
				v, ok := strings.CutPrefix(strings.TrimSpace(ln), "#EXTINF:")
				if !ok {
					continue
				}
				d, perr := strconv.ParseFloat(strings.TrimSuffix(v, ","), 64)
				if perr != nil {
					t.Fatalf("EXTINF %q: %v", ln, perr)
				}
				if d < tc.seconds-0.1 || d > tc.seconds+0.1 {
					t.Errorf("a segment of %.3f s, want %.0f s", d, tc.seconds)
				}
			}
			if same := plan.SourceID() == before.SourceID(); same != tc.samePlan {
				t.Errorf("same SourceID as before the byte budget: %v, want %v", same, tc.samePlan)
			}

			// A segment URL of the playlist this file had before the byte budget.
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				p, berr := h.buildPlanWith(r, "m1", item(tc.bps), streams, nil)
				if berr != nil {
					http.Error(w, berr.Error(), http.StatusNotFound)
					return
				}
				name := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/"), onDemandPrefix)
				h.servePlanResourceData(w, r, "m1", p, nil, name, trace.SpanFromContext(r.Context()))
			}))
			defer srv.Close()
			res, err := http.Get(srv.URL + "/" + onDemandPrefix + "seg00001.m4s?" + planSourceParam + "=" + before.SourceID())
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			want := http.StatusGone
			if tc.samePlan {
				want = http.StatusOK
			}
			if res.StatusCode != want {
				t.Errorf("old segment URL: %d, want %d", res.StatusCode, want)
			}
		})
	}
}
