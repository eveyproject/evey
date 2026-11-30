package compat

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNotification_BothForms(t *testing.T) {
	at := time.Unix(1_900_000_000, 0).In(time.FixedZone("x", 3600))
	n, err := Notification("plg", "media.added", "host", map[string]any{"id": "m1"}, at)
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"m1"}`, n.GetPayloadJson())
	assert.Equal(t, at.UTC().Format(time.RFC3339), n.GetOccurredAt())
	assert.True(t, strings.HasSuffix(n.GetOccurredAt(), "Z"), "occurred_at is UTC")
	assert.Equal(t, map[string]any{"id": "m1"}, n.GetPayload().AsMap()) //nolint:staticcheck // deprecated form still filled
	assert.True(t, n.GetTimestamp().AsTime().Equal(at))                 //nolint:staticcheck // idem
}

func TestMediaItem_ExtraFieldsBothForms(t *testing.T) {
	item := &library.MediaItem{ID: "m1", LibraryID: "lib1", Title: "T"}
	pb := MediaItem(item, map[string]any{"rating": "PG"})
	assert.JSONEq(t, `{"rating":"PG"}`, pb.GetExtraFieldsJson())
	assert.Equal(t, map[string]any{"rating": "PG"}, pb.GetExtraFields().AsMap()) //nolint:staticcheck // deprecated form still filled
	pb = MediaItem(item, nil)
	assert.Empty(t, pb.GetExtraFieldsJson())
	assert.Nil(t, pb.GetExtraFields()) //nolint:staticcheck // idem
}

func TestMediaItem_NoYear(t *testing.T) {
	pb := MediaItem(&library.MediaItem{ID: "m2", LibraryID: "lib1", Title: "No Year"}, nil)
	assert.Equal(t, int32(0), pb.Year)
	assert.Nil(t, pb.ProviderIds)
	assert.Nil(t, MediaItem(nil, nil))
}

func TestMediaStream_AllFieldsAndBothBitrates(t *testing.T) {
	w, h, depth, ch := 3840, 2160, 10, 6
	hdr := "hdr10"
	br := int64(25_000_000)
	pb := MediaStream(&library.MediaStream{
		StreamIndex: 2, StreamType: library.StreamTypeVideo, Codec: "hevc", Language: "eng", Title: "Main",
		IsDefault: true, Width: &w, Height: &h, BitDepth: &depth, Channels: &ch, HDRType: &hdr, Bitrate: &br,
	})
	assert.Equal(t, int32(2), pb.GetIndex())
	assert.Equal(t, "video", pb.GetStreamType())
	assert.Equal(t, "hevc", pb.GetCodec())
	assert.Equal(t, "eng", pb.GetLanguage())
	assert.Equal(t, "Main", pb.GetTitle())
	assert.True(t, pb.GetDefault())
	assert.Equal(t, int32(3840), pb.GetWidth())
	assert.Equal(t, int32(2160), pb.GetHeight())
	assert.Equal(t, int32(10), pb.GetBitDepth())
	assert.Equal(t, int32(6), pb.GetChannels())
	assert.Equal(t, "hdr10", pb.GetHdrType())
	assert.Equal(t, int32(25_000_000), pb.GetBitrateBps())
	assert.Equal(t, int64(25_000_000), pb.GetBitrate()) //nolint:staticcheck // deprecated, still filled
	assert.Nil(t, MediaStream(nil))
}

func TestMediaStream_BitrateBpsClamped(t *testing.T) {
	ptr := func(v int64) *int64 { return &v }
	for _, tc := range []struct {
		in   *int64
		want int32
	}{
		{nil, 0},
		{ptr(8_000_000), 8_000_000},
		{ptr(math.MaxInt32 + 1), math.MaxInt32},
		{ptr(-5), -5},
	} {
		pb := MediaStream(&library.MediaStream{StreamType: library.StreamTypeVideo, Bitrate: tc.in})
		assert.Equal(t, tc.want, pb.GetBitrateBps())
		if tc.in != nil {
			assert.Equal(t, *tc.in, pb.GetBitrate()) //nolint:staticcheck // the deprecated field keeps the exact value
		}
	}
}

// A nil usage record (no runner) still reads the answer.
func TestAnswer_NilUsage(t *testing.T) {
	_, err := Answer(context.Background(), (*plugin.APIUsage)(nil), "plg", nil)
	require.NoError(t, err)
}

func TestAnswer_HistoryUsersCarryPictureAndLanguages(t *testing.T) {
	a, err := Answer(context.Background(), nil, "plg", &pluginv1.EventResponse{
		Handled: true,
		HistoryUsers: &pluginv1.HistoryUsersResult{Users: []*pluginv1.HistoryUser{{
			Id: "u1", Name: "Ann", AvatarBase64: "iVBORw0KGgo=",
			AudioLanguage: "fre", SubtitleLanguage: "eng", SubtitleMode: "Always",
		}}},
	})
	require.NoError(t, err)
	require.NotNil(t, a.HistoryUsers)
	assert.Equal(t, []plugin.HistoryUser{{
		ID: "u1", Name: "Ann", AvatarBase64: "iVBORw0KGgo=",
		AudioLanguage: "fre", SubtitleLanguage: "eng", SubtitleMode: "Always",
	}}, a.HistoryUsers.Users, "passed as sent: the import checks and normalizes them")
}

func TestAnswer_HistoryUsersCarryParentalAndLibrariesBounded(t *testing.T) {
	tags := make([]string, maxHistoryUserTags+5)
	for i := range tags {
		tags[i] = "t"
	}
	a, err := Answer(context.Background(), nil, "plg", &pluginv1.EventResponse{
		Handled: true,
		HistoryUsers: &pluginv1.HistoryUsersResult{Users: []*pluginv1.HistoryUser{{
			Id: "u1", HasParentalLimit: true, ParentalMaxAge: 12, BlockedTags: tags,
			Libraries: []*pluginv1.SourceLibrary{{Name: "Films", Paths: []string{"/media/films"}}},
		}}},
	})
	require.NoError(t, err)
	require.Len(t, a.HistoryUsers.Users, 1)
	u := a.HistoryUsers.Users[0]
	assert.True(t, u.HasParentalLimit)
	assert.Equal(t, 12, u.ParentalMaxAge)
	assert.Len(t, u.BlockedTags, maxHistoryUserTags)
	assert.False(t, u.AllLibraries)
	assert.Equal(t, []plugin.SourceLibrary{{Name: "Films", Paths: []string{"/media/films"}}}, u.Libraries)
}
