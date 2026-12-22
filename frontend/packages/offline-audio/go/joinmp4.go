package offlineaudio

// joinmp4.go - the reassembly for a player that opens no Matroska: the slices
// are joined exactly as JoinSlices does, then the joined film is repackaged
// as MP4 without re-encoding. The slices stay Matroska on the wire, so the
// server keeps one way of producing a reduced download.

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/gravity-zero/mkvgo/mkv"
	"github.com/gravity-zero/mkvgo/mp4"
)

const errRemuxFailed = "remux-failed"

// The repackaging half is cancelled through its context: unlike the join it
// has no slice boundary to stop at.
var (
	mp4CancelMu sync.Mutex
	mp4Cancel   context.CancelFunc
)

// CancelJoinMP4 stops a running JoinSlicesMP4, whichever half it is in.
func CancelJoinMP4() {
	CancelJoin()
	mp4CancelMu.Lock()
	defer mp4CancelMu.Unlock()
	if mp4Cancel != nil {
		mp4Cancel()
	}
}

// JoinSlicesMP4 assembles the slices of dir into an MP4 at outPath. Progress
// is JoinPermille: the join fills the first half, the repackaging the second.
// Like JoinSlices it keeps the slices and leaves outPath absent on failure.
// It needs room for the joined film twice until it returns.
func JoinSlicesMP4(dir string, count int, outPath string, durationMs int64) (err error) {
	joined := outPath + ".joined.mkv"
	tmp := outPath + ".remuxing"
	_ = os.Remove(joined)
	_ = os.Remove(tmp)
	defer func() {
		_ = os.Remove(joined)
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()

	if err = JoinSlices(dir, count, joined, durationMs); err != nil {
		return err
	}
	joinProgress.Store(500)

	ctx, cancel := context.WithCancel(context.Background())
	mp4CancelMu.Lock()
	mp4Cancel = cancel
	mp4CancelMu.Unlock()
	defer func() {
		mp4CancelMu.Lock()
		mp4Cancel = nil
		mp4CancelMu.Unlock()
		cancel()
	}()

	err = mp4.RemuxToMP4(ctx, joined, tmp, mp4.Options{
		FastStart:         true,
		SkipUnsupported:   true,
		FlattenStyledSubs: true,
		Progress: mkv.ProgressFunc(func(done, total int64) {
			if total > 0 {
				joinProgress.Store(min(500+done*500/total, 999))
			}
		}),
	})
	if ctx.Err() != nil || joinCancelled.Load() {
		return fmt.Errorf("%s: cancelled", errCancelled)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", errRemuxFailed, err)
	}
	if err = enableLeadTracks(tmp); err != nil {
		return fmt.Errorf("%s: %w", errRemuxFailed, err)
	}
	if err = os.Rename(tmp, outPath); err != nil {
		return fmt.Errorf("%s: %w", errRemuxFailed, err)
	}
	joinProgress.Store(1000)
	return nil
}
