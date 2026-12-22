package mkvgo

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	extmkv "github.com/gravity-zero/mkvgo/mkv"
	"github.com/gravity-zero/mkvgo/mkv/writer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeFlaglessMKV writes a one-video-track Matroska file whose track is not
// flagged default, as ffmpeg writes them.
func writeFlaglessMKV(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer func() { _ = f.Close() }()

	w, h := uint32(1152), uint32(720)
	c := &extmkv.Container{
		Info: extmkv.SegmentInfo{TimecodeScale: 1_000_000, MuxingApp: "test", WritingApp: "test"},
		Tracks: []extmkv.Track{{
			ID:                1,
			Type:              extmkv.VideoTrack,
			Codec:             "V_MPEG4/ISO/AVC",
			CodecPrivate:      []byte{0x01, 0x64, 0x00, 0x28},
			Width:             &w,
			Height:            &h,
			DefaultDurationNs: 40_000_000,
			IsDefault:         false,
		}},
	}
	mw := writer.NewMKVWriter(f)
	require.NoError(t, mw.WriteStart())
	require.NoError(t, mw.WriteMetadata(c, c.Tracks, 400))
	var blocks []extmkv.Block
	for i := range 10 {
		blocks = append(blocks, extmkv.Block{TrackNumber: 1, Timecode: int64(i) * 40, Keyframe: i == 0, Data: []byte{byte(i), 0x02, 0x03}})
	}
	require.NoError(t, mw.WriteClusterWithCues(0, 1_000_000, blocks))
	require.NoError(t, mw.Finalize())
}

// A source that flags no default track must still come out with its picture
// enabled: a disabled video track is a black screen on Apple players.
func TestRemuxToMP4_EnablesTheLeadTrackOfAFlaglessSource(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "in.mkv")
	out := filepath.Join(dir, "out.mp4")
	writeFlaglessMKV(t, src)

	require.NoError(t, New().RemuxToMP4(context.Background(), src, out))

	assert.Equal(t, []byte{7}, trackFlags(t, out), "the only video track is disabled")
}
