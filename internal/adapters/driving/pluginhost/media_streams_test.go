package pluginhost

import (
	"context"
	"errors"
	"testing"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeStreamQuerier struct {
	streams map[shared.MediaItemID][]*library.MediaStream
	err     error
	asked   []shared.MediaItemID
}

func (f *fakeStreamQuerier) GetByMediaItemIDs(_ context.Context, ids []shared.MediaItemID) (map[shared.MediaItemID][]*library.MediaStream, error) {
	f.asked = append(f.asked, ids...)
	if f.err != nil {
		return nil, f.err
	}
	out := map[shared.MediaItemID][]*library.MediaStream{}
	for _, id := range ids {
		if s, ok := f.streams[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}

func TestGetMediaStreams_ReturnsProbedStreams(t *testing.T) {
	w, h, depth, ch := 1920, 1080, 8, 2
	vbr, abr := int64(5_000_000), int64(192_000)
	hdr := "sdr"
	q := &fakeStreamQuerier{streams: map[shared.MediaItemID][]*library.MediaStream{"m1": {
		{StreamIndex: 0, StreamType: library.StreamTypeVideo, Codec: "h264", Width: &w, Height: &h, BitDepth: &depth, HDRType: &hdr, Bitrate: &vbr, IsDefault: true},
		{StreamIndex: 1, StreamType: library.StreamTypeAudio, Codec: "aac", Language: "fra", Channels: &ch, Bitrate: &abr, Title: "VF"},
		{StreamIndex: 2, StreamType: library.StreamTypeSubtitle, Codec: "subrip", Language: "eng"},
		{StreamIndex: 3, StreamType: library.StreamTypeAttachment, Codec: "ttf"},
	}}}
	srv := newTestHostServer().WithMediaStreams(q)
	resp, err := srv.GetMediaStreams(ctxWithPluginID("plg-1"), &pluginv1.GetMediaStreamsRequest{MediaItemId: "m1"})
	require.NoError(t, err)
	require.Len(t, resp.Streams, 3, "video, audio and subtitles; attachments left out")
	v, a, s := resp.Streams[0], resp.Streams[1], resp.Streams[2]
	assert.Equal(t, "video", v.GetStreamType())
	assert.Equal(t, int32(1920), v.GetWidth())
	assert.Equal(t, int32(5_000_000), v.GetBitrateBps())
	assert.Equal(t, int64(5_000_000), v.GetBitrate()) //nolint:staticcheck // deprecated, still filled
	assert.Equal(t, "sdr", v.GetHdrType())
	assert.True(t, v.GetDefault())
	assert.Equal(t, "audio", a.GetStreamType())
	assert.Equal(t, int32(2), a.GetChannels())
	assert.Equal(t, int32(192_000), a.GetBitrateBps())
	assert.Equal(t, int64(192_000), a.GetBitrate()) //nolint:staticcheck // idem
	assert.Equal(t, "VF", a.GetTitle())
	assert.Equal(t, "subtitle", s.GetStreamType())
	assert.Equal(t, "eng", s.GetLanguage())
	assert.Equal(t, int32(2), s.GetIndex())
}

func TestGetMediaStreams_ItemWithoutStreamsIsEmpty(t *testing.T) {
	srv := newTestHostServer().WithMediaStreams(&fakeStreamQuerier{})
	resp, err := srv.GetMediaStreams(ctxWithPluginID("plg-1"), &pluginv1.GetMediaStreamsRequest{MediaItemId: "m1"})
	require.NoError(t, err)
	assert.Empty(t, resp.Streams)
}

// An unknown item is NotFound, as for GetMediaItem, and its streams are not read.
func TestGetMediaStreams_UnknownItemNotFound(t *testing.T) {
	q := &fakeStreamQuerier{streams: map[shared.MediaItemID][]*library.MediaStream{"ghost": {{StreamType: library.StreamTypeVideo}}}}
	srv := newTestHostServer().WithMediaStreams(q)
	_, err := srv.GetMediaStreams(ctxWithPluginID("plg-1"), &pluginv1.GetMediaStreamsRequest{MediaItemId: "ghost"})
	assert.Equal(t, codes.NotFound, status.Code(err))
	assert.Empty(t, q.asked)
}

func TestGetMediaStreams_Errors(t *testing.T) {
	srv := newTestHostServer().WithMediaStreams(&fakeStreamQuerier{})
	_, err := srv.GetMediaStreams(ctxWithPluginID("plg-1"), &pluginv1.GetMediaStreamsRequest{})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))

	srv = newTestHostServer().WithMediaStreams(&fakeStreamQuerier{err: errors.New("db down")})
	_, err = srv.GetMediaStreams(ctxWithPluginID("plg-1"), &pluginv1.GetMediaStreamsRequest{MediaItemId: "m1"})
	assert.Equal(t, codes.Internal, status.Code(err))

	_, err = newTestHostServer().GetMediaStreams(ctxWithPluginID("plg-1"), &pluginv1.GetMediaStreamsRequest{MediaItemId: "m1"})
	assert.Equal(t, codes.Unimplemented, status.Code(err))
}
