package transcoding

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/transcoding"
)

// lockedBuffer lets the orchestrator's goroutines and the test share a log sink.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) waits(t *testing.T) []map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(b.buf.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &rec))
		if rec["msg"] == "audio_orchestrator: segment waited for" {
			out = append(out, rec)
		}
	}
	return out
}

// The first segment of a session started for the player is logged with how
// long the player waited. A segment already on disk, or one the running
// session delivers in time, is not.
func TestAudioOrchestrator_SegmentWait_IsLoggedOncePerStartedSession(t *testing.T) {
	cache, _ := newTestCache(t)
	fp := minimalAudioFp()

	proc := newFakeAudioProcess()
	proc.onStart = func(opts transcoding.AudioProcessOpts) *audioFakeHandle {
		writeAudioSegment(t, cache, fp, opts.StartNumber)
		return newAudioFakeHandle()
	}
	o := NewAudioSegmentOrchestrator(cache, proc)
	defer func() { _ = o.Close() }()
	sink := &lockedBuffer{}
	o.logger = slog.New(slog.NewJSONHandler(sink, nil))

	// No session yet: one is started for the segment.
	require.NoError(t, o.EnsureAudioSegment(context.Background(), fp, 600))
	// On disk already: the fast path.
	require.NoError(t, o.EnsureAudioSegment(context.Background(), fp, 600))
	// The running session writes the next segment shortly after it is asked for.
	go func() {
		time.Sleep(50 * time.Millisecond)
		writeAudioSegment(t, cache, fp, 601)
	}()
	require.NoError(t, o.EnsureAudioSegment(context.Background(), fp, 601))

	waits := sink.waits(t)
	require.Len(t, waits, 1, "one line for the started session, none for the disk hit nor the short wait")
	assert.Equal(t, "spawned", waits[0]["session"])
	assert.EqualValues(t, 600, waits[0]["seg"])
	assert.Equal(t, fp.MediaID, waits[0]["media_id"])
	assert.Contains(t, waits[0], "wait_ms")
	assert.Equal(t, 1, proc.startCount())
}

// A wait that fails on a running session is logged with its error.
func TestAudioOrchestrator_SegmentWait_FailureOnRunningSessionIsLogged(t *testing.T) {
	cache, _ := newTestCache(t)
	fp := minimalAudioFp()

	proc := newFakeAudioProcess()
	proc.onStart = func(opts transcoding.AudioProcessOpts) *audioFakeHandle {
		writeAudioSegment(t, cache, fp, opts.StartNumber)
		return newAudioFakeHandle()
	}
	o := NewAudioSegmentOrchestrator(cache, proc)
	defer func() { _ = o.Close() }()
	sink := &lockedBuffer{}
	o.logger = slog.New(slog.NewJSONHandler(sink, nil))

	require.NoError(t, o.EnsureAudioSegment(context.Background(), fp, 600))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	require.Error(t, o.EnsureAudioSegment(ctx, fp, 601))

	waits := sink.waits(t)
	require.Len(t, waits, 2)
	assert.Equal(t, "live", waits[1]["session"])
	assert.EqualValues(t, 601, waits[1]["seg"])
	assert.Contains(t, waits[1], "err")
}
