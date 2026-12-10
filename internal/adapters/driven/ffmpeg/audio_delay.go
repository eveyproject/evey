package ffmpeg

// Source audio start-delay probe for the library diagnosis (Media Health):
// how far a file's audio tracks start AFTER its video. Playback never reads
// it: a track's declared start is kept like any other timestamp.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eveyproject/evey/internal/pkg/procfork"
)

// audioDelayProbeBinary mirrors seekLandingBinary: the bundled ffprobe.
const audioDelayProbeBinary = "ffprobe"

// audioDelayProbeStream is the minimal ffprobe JSON the delay probe reads.
type audioDelayProbeStream struct {
	CodecType   string `json:"codec_type"`
	StartTime   string `json:"start_time"`
	Disposition struct {
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
}

// ProbeMaxAudioStartDelaySec is the LARGEST start delay across the file's
// audio tracks. Consumed by the admin seek-index scan through the
// maintenance.AudioDelayProber port. 0 when the file has no measurable
// video+audio start_time pair.
func (p *Prober) ProbeMaxAudioStartDelaySec(ctx context.Context, filePath string) (float64, error) {
	out, err := runAudioDelayProbe(ctx, p.binary, filePath)
	if err != nil {
		return 0, err
	}
	return parseMaxAudioStartDelay(out)
}

// audioDelayProbeTimeout bounds the ffprobe run: the library can sit on a
// network mount, and a probe hung on a dead share must not wedge the caller -
// the seek-index scan holds the job-subsystem lock for its whole run, so an
// unbounded probe would block every future maintenance job until restart.
const audioDelayProbeTimeout = 15 * time.Second

func runAudioDelayProbe(ctx context.Context, binary, filePath string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, audioDelayProbeTimeout)
	defer cancel()
	out, err := procfork.Output(ctx, procfork.Options{Class: procfork.Probe, Site: "audio_delay.probe"}, binary,
		"-v", "error",
		"-show_entries", "stream=codec_type,start_time:stream_disposition=attached_pic",
		"-of", "json",
		filePath,
	)
	if err != nil {
		return nil, fmt.Errorf("ffprobe audio-delay: %w", err)
	}
	return out, nil
}

func parseMaxAudioStartDelay(out []byte) (float64, error) {
	var probe struct {
		Streams []audioDelayProbeStream `json:"streams"`
	}
	if err := json.Unmarshal(out, &probe); err != nil {
		return 0, fmt.Errorf("ffprobe audio-delay parse: %w", err)
	}
	videoStart, videoOK := 0.0, false
	maxDelay := 0.0
	for _, s := range probe.Streams {
		if s.CodecType == "video" && !videoOK && s.Disposition.AttachedPic == 0 {
			videoStart, videoOK = parseProbeSeconds(s.StartTime)
		}
	}
	if !videoOK {
		return 0, nil
	}
	for _, s := range probe.Streams {
		if s.CodecType != "audio" {
			continue
		}
		if start, ok := parseProbeSeconds(s.StartTime); ok {
			if d := start - videoStart; d > maxDelay {
				maxDelay = d
			}
		}
	}
	return maxDelay, nil
}

// parseProbeSeconds parses ffprobe's start_time ("0.900000", "N/A" or empty).
func parseProbeSeconds(s string) (float64, bool) {
	if s == "" || s == "N/A" {
		return 0, false
	}
	var v float64
	if _, err := fmt.Sscanf(s, "%g", &v); err != nil {
		return 0, false
	}
	return v, true
}

// videoCompositionDelayCache memoises the probe per (path,size,mtime): the
// value is a property of the file.
var videoCompositionDelayCache sync.Map

// videoCompositionDelayCacheLen and videoCompositionDelayCacheCap bound
// videoCompositionDelayCache: a server running for weeks against a library
// whose files get replaced/re-encoded would otherwise keep one entry per stale
// identity forever, so past the cap the whole map is dropped and entries
// re-derive lazily.
var videoCompositionDelayCacheLen atomic.Int64

const videoCompositionDelayCacheCap = 8192

// VideoCompositionDelaySec is the seconds by which the source's VIDEO is
// presented late once packaged as MP4: has_b_frames / fps.
//
// MP4 forbids a negative DTS, so a stream with B-frames has its first frame
// PRESENTED at that offset (measured on real files: 42 ms for 1 B-frame, 83 ms
// for 2, at 23.976 fps - matching ffprobe's has_b_frames exactly). The muxed
// pipeline shifted audio and video together and stayed in sync; an audio
// rendition served as its own stream starts at 0 and runs EARLY by this much.
//
// Best-effort: any probe failure returns 0 (no shift), which is the pre-feature
// behaviour - a rendition must never fail to start because a probe did.
// BundledVideoCompositionDelaySec is VideoCompositionDelaySec against the
// bundled ffprobe. It exists so callers that only know a path (the HTTP audio
// rendition wiring) do not have to name the binary themselves.
func BundledVideoCompositionDelaySec(ctx context.Context, filePath string) float64 {
	return VideoCompositionDelaySec(ctx, audioDelayProbeBinary, filePath)
}

func VideoCompositionDelaySec(ctx context.Context, ffprobeBinary, filePath string) float64 {
	r := videoReorderFor(ctx, ffprobeBinary, filePath)
	if r.hasBFrames <= 0 || r.fps <= 0 {
		return 0 // no reorder → the first frame is presented at 0
	}
	return float64(r.hasBFrames) / r.fps
}

// BundledVideoFrameRate is the source video's average frame rate (0 when unknown).
func BundledVideoFrameRate(ctx context.Context, filePath string) float64 {
	return videoReorderFor(ctx, audioDelayProbeBinary, filePath).fps
}

type videoReorder struct {
	hasBFrames int
	fps        float64
}

func videoReorderFor(ctx context.Context, ffprobeBinary, filePath string) videoReorder {
	fi, err := os.Stat(filePath)
	if err != nil {
		return videoReorder{}
	}
	key := fmt.Sprintf("%s|%d|%d", filePath, fi.Size(), fi.ModTime().UnixNano())
	if v, ok := videoCompositionDelayCache.Load(key); ok {
		if r, isReorder := v.(videoReorder); isReorder {
			return r
		}
	}
	r := probeVideoReorder(ctx, ffprobeBinary, filePath)
	if videoCompositionDelayCacheLen.Add(1) > videoCompositionDelayCacheCap {
		videoCompositionDelayCache.Clear()
		videoCompositionDelayCacheLen.Store(1)
	}
	videoCompositionDelayCache.Store(key, r)
	return r
}

func probeVideoReorder(ctx context.Context, binary, filePath string) videoReorder {
	out, err := procfork.Output(ctx, procfork.Options{Class: procfork.Probe, Site: "audio_delay.composition_delay"}, binary,
		"-v", "quiet",
		"-select_streams", "v:0",
		"-print_format", "json",
		"-show_entries", "stream=has_b_frames,avg_frame_rate",
		filePath,
	)
	if err != nil {
		return videoReorder{}
	}
	var parsed struct {
		Streams []struct {
			HasBFrames   int    `json:"has_b_frames"`
			AvgFrameRate string `json:"avg_frame_rate"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || len(parsed.Streams) == 0 {
		return videoReorder{}
	}
	s := parsed.Streams[0]
	return videoReorder{hasBFrames: s.HasBFrames, fps: parseFPS(s.AvgFrameRate)}
}

// parseFPS reads ffprobe's "24000/1001" rational. Returns 0 when unusable.
func parseFPS(raw string) float64 {
	num, den, ok := strings.Cut(strings.TrimSpace(raw), "/")
	if !ok {
		return 0
	}
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if err1 != nil || err2 != nil || d == 0 {
		return 0
	}
	return n / d
}
