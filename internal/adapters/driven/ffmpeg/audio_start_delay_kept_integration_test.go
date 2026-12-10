package ffmpeg

// An audio track that starts after the picture is played where the container
// puts it. That offset is how a dub is aligned to a cut, every player honours
// it, and the server used to cancel it: a dub whose track starts 1.24 s late
// was served 1.24 s early. These tests go through the production entry points
// (Start, StartAudioOnly), the ones that probe the file, and decode what they
// wrote: the arbiter is the sound in the segments, not the argument list.
//
// OPT-IN like the other transcode itests: `make transcode-itest`, or
//
//	EVEY_TRANSCODE_ITEST=1 go test ./internal/adapters/driven/ffmpeg/ -run TestTrackStartDelayIsKept -v

import (
	"bufio"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/domain/transcoding"
)

// playlistSegmentStart is where the n-th segment of a media playlist starts
// on its timeline: the playlist's first segment time plus the EXTINF before it.
func playlistSegmentStart(t *testing.T, playlist string, firstSec float64, n int) float64 {
	t.Helper()
	f, err := os.Open(playlist)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	at, seen := firstSec, 0
	sc := bufio.NewScanner(f)
	for sc.Scan() && seen < n {
		line := sc.Text()
		if !strings.HasPrefix(line, "#EXTINF:") {
			continue
		}
		d, perr := strconv.ParseFloat(strings.TrimSuffix(strings.TrimPrefix(line, "#EXTINF:"), ","), 64)
		if perr != nil {
			t.Fatalf("EXTINF %q: %v", line, perr)
		}
		at += d
		seen++
	}
	if seen < n {
		t.Fatalf("%s lists %d segments, want at least %d", playlist, seen, n)
	}
	return at
}

func waitProcess(t *testing.T, h transcoding.HLSProcessHandle) {
	t.Helper()
	select {
	case <-h.Done():
	case <-time.After(3 * time.Minute):
		_ = h.Stop()
		t.Fatal("ffmpeg session did not finish")
	}
	if err := h.Err(); err != nil {
		t.Fatalf("ffmpeg session: %v", err)
	}
}

func TestTrackStartDelayIsKeptIntegration(t *testing.T) {
	if os.Getenv("EVEY_TRANSCODE_ITEST") != "1" {
		t.Skip("integration test: set EVEY_TRANSCODE_ITEST=1 (use `make transcode-itest` - needs the bundled ffmpeg)")
	}
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not in PATH", bin)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	const delay = 0.9
	clean, delayed := genDelayedAudioSource(t, ctx, t.TempDir(), delay)

	// The rendition the web player was served: the separate audio playlist.
	rendition := func(t *testing.T, src string, startSec float64, startNumber int) (dir string) {
		t.Helper()
		dir = t.TempDir()
		h, err := NewHLSTranscoder().StartAudioOnly(ctx, transcoding.AudioProcessOpts{
			FilePath:         src,
			OutputDir:        dir,
			SourceTrackIdx:   0,
			AudioCodec:       "aac",
			AudioBitrate:     128,
			MaxAudioChannels: 2,
			StartSec:         startSec,
			StartNumber:      startNumber,
		})
		if err != nil {
			t.Fatalf("StartAudioOnly: %v", err)
		}
		waitProcess(t, h)
		return dir
	}
	renditionOffset := func(t *testing.T, src string) float64 {
		t.Helper()
		dir := rendition(t, src, 0, 0)
		at := playlistSegmentStart(t, filepath.Join(dir, "audio_0.m3u8"), 0, 2)
		return correlateAudio(t, ctx, dir, filepath.Join(dir, "audio_0_init.mp4"),
			filepath.Join(dir, "audio_0_002.m4s"), clean, at)
	}

	t.Run("rendition_control_clean_source", func(t *testing.T) {
		if off := renditionOffset(t, clean); math.Abs(off) > 0.25 {
			t.Errorf("a source without delay: content offset %+.3fs, want ~0 - the probe is broken", off)
		}
	})

	t.Run("rendition_keeps_the_delay", func(t *testing.T) {
		// Content heard at a time belongs 0.9 s earlier in the clean source:
		// the track still starts 0.9 s after the picture.
		if off := renditionOffset(t, delayed); math.Abs(off-(-delay)) > 0.25 {
			t.Errorf("content offset %+.3fs, want ~%+.3fs: the track's declared start was not kept", off, -delay)
		}
	})

	t.Run("rendition_seek_keeps_the_delay", func(t *testing.T) {
		dir := rendition(t, delayed, 15, 5)
		segs, _ := filepath.Glob(filepath.Join(dir, "audio_0_0*.m4s"))
		if len(segs) == 0 {
			t.Fatalf("no segment in %s", dir)
		}
		if off := correlateAudio(t, ctx, dir, filepath.Join(dir, "audio_0_init.mp4"), segs[0], clean, 15); math.Abs(off-(-delay)) > 0.3 {
			t.Errorf("seek at 15 s: content offset %+.3fs, want ~%+.3fs", off, -delay)
		}
	})

	// The muxed ladder: video and audio written by one ffmpeg.
	t.Run("muxed_keeps_the_delay", func(t *testing.T) {
		dir := t.TempDir()
		h, err := NewHLSTranscoder().Start(ctx, transcoding.HLSProcessOpts{
			FilePath:           delayed,
			OutputDir:          dir,
			VideoDecision:      "transcode",
			AudioDecision:      "transcode",
			AudioTrackIndex:    0,
			SubtitleTrackIndex: -1,
			UseFMP4:            true,
			Profiles: []transcoding.HLSProfile{
				{Name: "180p-itest", Width: 320, Height: 180, VideoBitrate: 800, AudioBitrate: 128},
			},
		})
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		waitProcess(t, h)
		segs, _ := filepath.Glob(filepath.Join(dir, "stream_0_[0-9]*.m4s"))
		if len(segs) < 3 {
			t.Fatalf("want 3 segments in %s, got %d", dir, len(segs))
		}
		at := playlistSegmentStart(t, filepath.Join(dir, "stream_0.m3u8"), 0, 2)
		if off := correlateAudio(t, ctx, dir, filepath.Join(dir, "stream_0_init.mp4"), segs[2], clean, at); math.Abs(off-(-delay)) > 0.25 {
			t.Errorf("content offset %+.3fs, want ~%+.3fs: the track's declared start was not kept", off, -delay)
		}
	})
}
