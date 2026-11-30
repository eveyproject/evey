package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"

	extmkv "github.com/gravity-zero/mkvgo/mkv"
)

// A damaged region a subtitle read passed over is named in the log with the
// file and where the lost cues sat.
func TestSubtitleReadOptions_NamesTheDamagedRegion(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	opts := subtitleReadOptions(context.Background(), "/media/a.mkv")
	if len(opts) != 1 || opts[0].OnSkip == nil {
		t.Fatal("no OnSkip: a damaged region would pass unnoticed")
	}
	opts[0].OnSkip(extmkv.DamagedRange{StartOffset: 1260397864, EndOffset: 1272589017, ApproxStartMs: 2833497, ApproxEndMs: 2864153})
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("%v: %s", err, buf.String())
	}
	want := map[string]any{"level": "WARN", "path": "/media/a.mkv", "start_offset": 1260397864.0, "end_offset": 1272589017.0,
		"approx_start_ms": 2833497.0, "approx_end_ms": 2864153.0}
	for k, v := range want {
		if line[k] != v {
			t.Errorf("%s = %v, want %v", k, line[k], v)
		}
	}
}

// A read where every picture fails names the first at WARN and leaves the
// rest at DEBUG; a damaged region is still named each time.
func TestSubtitleReadOptions_OnePictureWarnPerRead(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	skip := subtitleReadOptions(context.Background(), "/media/a.mkv")[0].OnSkip
	bad := extmkv.DamagedRange{StartOffset: -1, EndOffset: -1, Err: errors.New("not a subpicture")}
	for range 50 {
		skip(bad)
	}
	skip(extmkv.DamagedRange{StartOffset: 10, EndOffset: 20})
	skip(extmkv.DamagedRange{StartOffset: 30, EndOffset: 40})
	if got := strings.Count(buf.String(), `"level":"WARN"`); got != 3 {
		t.Fatalf("WARN lines = %d, want 3 (one picture, two regions):\n%s", got, buf.String())
	}

	// A new read starts its own count.
	buf.Reset()
	subtitleReadOptions(context.Background(), "/media/b.mkv")[0].OnSkip(bad)
	if got := strings.Count(buf.String(), `"level":"WARN"`); got != 1 {
		t.Fatalf("a new read's first failed picture: WARN lines = %d, want 1", got)
	}
}

// On a real file damaged in its middle, a PGS track is delivered whole but
// for the cues inside the region, and the region is named once.
//
//	EVEY_DAMAGED_MKV=/path/to/file.mkv EVEY_DAMAGED_PGS_TRACK=11 go test ./internal/adapters/driving/http/ -run TestExtractPGS_PassesOverADamagedRegion -v
func TestExtractPGS_PassesOverADamagedRegion(t *testing.T) {
	path := os.Getenv("EVEY_DAMAGED_MKV")
	if path == "" {
		t.Skip("set EVEY_DAMAGED_MKV (and EVEY_DAMAGED_PGS_TRACK) to a file damaged in its middle")
	}
	track := uint64(11)
	if v := os.Getenv("EVEY_DAMAGED_PGS_TRACK"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		track = n
	}
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	blob, err := extractPGSBlob(context.Background(), path, track, nil)
	if err != nil {
		t.Fatalf("extraction refused: %v", err)
	}
	h, err := decodePGSBlobHeader(blob)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(buf.String(), "passed over a damaged region"); n != 1 {
		t.Fatalf("region named %d times, want once: %s", n, buf.String())
	}
	t.Logf("%d cues delivered; %s", len(h.Cues), strings.TrimSpace(buf.String()))
}
