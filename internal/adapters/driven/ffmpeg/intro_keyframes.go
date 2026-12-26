package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/eveyproject/evey/internal/pkg/procfork"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// KeyframeRangeStreamer writes a Matroska holding every cued keyframe of
// filePath before endMs, as the trickplay's keyframe stream does for its
// interval.
type KeyframeRangeStreamer interface {
	WriteKeyframeRange(ctx context.Context, filePath string, endMs int64, w io.Writer) (KeyframeStreamStats, error)
}

// cardThumbSide is the side of the gray frames KeyframeThumbnails returns.
const cardThumbSide = 32

// WithKeyframeRangeStreamer lets KeyframeThumbnails read only the keyframes'
// blocks through the container index.
func (d *IntroDetector) WithKeyframeRangeStreamer(k KeyframeRangeStreamer) *IntroDetector {
	d.keyframes = k
	return d
}

// KeyframeThumbnails decodes the keyframes of filePath's first endSec seconds as
// 32x32 gray frames with their presentation times. Through the keyframe stream
// only the keyframes' blocks are read; a file the stream refuses (no index, not
// Matroska) is decoded with the non-key frames skipped, which reads the whole
// window but still decodes keyframes alone.
func (d *IntroDetector) KeyframeThumbnails(ctx context.Context, filePath string, endSec float64) ([]int64, [][]byte, error) {
	ctx, span := tracing.StartSpan(ctx, "ffmpeg.intro.KeyframeThumbnails")
	defer span.End()
	if filePath == "" || endSec <= 0 {
		return nil, nil, nil
	}
	if d.keyframes != nil && keyframeStreamExts[strings.ToLower(filepath.Ext(filePath))] {
		pts, frames, err := d.keyframeThumbsFromStream(ctx, filePath, endSec)
		if err == nil && len(frames) > 0 {
			return pts, frames, nil
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
	}
	return d.keyframeThumbsSkipping(ctx, filePath, endSec)
}

func cardFilter() string {
	return fmt.Sprintf("scale=%d:%d:flags=area,showinfo,format=gray", cardThumbSide, cardThumbSide)
}

// writeKeyframes turns a panic of the parser, which runs in its own goroutine,
// into the error of this file.
func (d *IntroDetector) writeKeyframes(ctx context.Context, filePath string, endSec float64, w io.Writer) (stats KeyframeStreamStats, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("keyframe stream panic: %v", r)
		}
	}()
	return d.keyframes.WriteKeyframeRange(ctx, filePath, int64(endSec*1000), w)
}

func (d *IntroDetector) keyframeThumbsFromStream(ctx context.Context, filePath string, endSec float64) ([]int64, [][]byte, error) {
	pr, pw := io.Pipe()
	type streamed struct {
		stats KeyframeStreamStats
		err   error
	}
	done := make(chan streamed, 1)
	started := make(chan struct{})
	go func() {
		stats, err := d.writeKeyframes(ctx, filePath, endSec, &firstWriteSignal{w: pw, started: started})
		pw.CloseWithError(err)
		done <- streamed{stats, err}
	}()
	select {
	case <-started:
	case s := <-done:
		if s.err != nil {
			return nil, nil, fmt.Errorf("keyframe stream: %w", s.err)
		}
		return nil, nil, errors.New("keyframe stream sent nothing")
	}
	cmd, finish, err := procfork.Command(ctx, procfork.Options{Class: procfork.Scan, Site: "intro.card_keyframes"}, d.binary,
		"-nostdin", "-v", "info",
		"-threads", strconv.Itoa(introFFmpegThreads()),
		"-copyts",
		"-f", "matroska", "-i", "pipe:0",
		"-an", "-sn", "-dn",
		"-fps_mode", "passthrough",
		"-vf", cardFilter(),
		"-f", "rawvideo", "-",
	)
	if err != nil {
		pr.CloseWithError(err)
		<-done
		return nil, nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdin = pr
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := d.runPausable(cmd)
	pr.CloseWithError(errors.New("card keyframes: ffmpeg exited"))
	s := <-done
	if runErr = finish(runErr, stderr.Bytes()); runErr != nil {
		return nil, nil, fmt.Errorf("ffmpeg card keyframes: %w", runErr)
	}
	if s.err != nil {
		return nil, nil, fmt.Errorf("keyframe stream: %w", s.err)
	}
	frames := splitFrames(stdout.Bytes())
	pts := parseShowinfoTimestamps(stderr.String())
	if len(pts) != len(frames) {
		return nil, nil, fmt.Errorf("card keyframes: %d frames, %d timestamps", len(frames), len(pts))
	}
	return pts, frames, nil
}

func (d *IntroDetector) keyframeThumbsSkipping(ctx context.Context, filePath string, endSec float64) ([]int64, [][]byte, error) {
	cmd, finish, err := procfork.Command(ctx, procfork.Options{Class: procfork.Scan, Site: "intro.card_keyframes"}, d.binary,
		"-nostdin", "-v", "info",
		"-threads", strconv.Itoa(introFFmpegThreads()),
		"-skip_frame", "nokey",
		"-t", strconv.FormatFloat(endSec, 'f', 3, 64),
		"-copyts",
		"-i", filePath,
		"-map", "0:v:0",
		"-an", "-sn", "-dn",
		"-fps_mode", "passthrough",
		"-vf", cardFilter(),
		"-f", "rawvideo", "-",
	)
	if err != nil {
		return nil, nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := d.runPausable(cmd)
	if runErr = finish(runErr, stderr.Bytes()); runErr != nil {
		return nil, nil, fmt.Errorf("ffmpeg card keyframes %s: %w", filePath, runErr)
	}
	frames := splitFrames(stdout.Bytes())
	pts := parseShowinfoTimestamps(stderr.String())
	if len(pts) != len(frames) {
		return nil, nil, fmt.Errorf("card keyframes: %d frames, %d timestamps", len(frames), len(pts))
	}
	return pts, frames, nil
}

func splitFrames(out []byte) [][]byte {
	const size = cardThumbSide * cardThumbSide
	frames := make([][]byte, 0, len(out)/size)
	for i := 0; i+size <= len(out); i += size {
		frames = append(frames, out[i:i+size])
	}
	return frames
}
