package postgres_test

import (
	"context"
	"testing"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/stretchr/testify/require"
)

// codec_string is the last column of the hand-numbered bulk INSERT. It must
// come back on the field it went in on, stay nil for a stream without one,
// and reach a row probed before the column existed through the one-time
// re-probe (RefreshProbedFields), which never erases a string it cannot read.
func TestMediaStreamRepo_CodecString_RoundTripsAndIsFilledByTheReprobe(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()

	libRepo := postgres.NewLibraryRepository(db)
	itemRepo := postgres.NewMediaItemRepository(db)
	streamRepo := postgres.NewMediaStreamRepository(db)
	ctx := context.Background()

	lib := newTestLibrary("cslib")
	require.NoError(t, libRepo.Create(ctx, lib))
	item := newTestMediaItem("csmi", lib.ID)
	require.NoError(t, itemRepo.Create(ctx, item))

	width, height, channels, track := 3840, 2160, 2, 1
	probed := "hev1.2.4.H153.B0"
	require.NoError(t, streamRepo.CreateBatch(ctx, []*library.MediaStream{
		{ID: "cs1", MediaItemID: item.ID, StreamIndex: 0, StreamType: "video", Codec: "hevc", Width: &width, Height: &height, SourceTrackID: &track},
		{ID: "cs2", MediaItemID: item.ID, StreamIndex: 1, StreamType: "audio", Codec: "aac", Channels: &channels},
	}))

	byID := func() map[string]*library.MediaStream {
		got, err := streamRepo.GetByMediaItemID(ctx, item.ID)
		require.NoError(t, err)
		m := map[string]*library.MediaStream{}
		for _, s := range got {
			m[s.ID] = s
		}
		return m
	}
	require.Nil(t, byID()["cs1"].CodecString, "a row written without a string has none")

	// The re-probe reads the string and fills the row.
	reprobe := []*library.MediaStream{
		{MediaItemID: item.ID, StreamIndex: 0, StreamType: "video", Codec: "hevc", Width: &width, Height: &height, CodecString: &probed},
		{MediaItemID: item.ID, StreamIndex: 1, StreamType: "audio", Codec: "aac", Channels: &channels},
	}
	res, err := streamRepo.RefreshProbedFields(ctx, item.ID, reprobe)
	require.NoError(t, err)
	require.Equal(t, 1, res.Changed)
	got := byID()
	require.NotNil(t, got["cs1"].CodecString)
	require.Equal(t, probed, *got["cs1"].CodecString)
	require.NotNil(t, got["cs1"].SourceTrackID, "the neighbouring column is untouched")
	require.Equal(t, 1, *got["cs1"].SourceTrackID)
	require.Nil(t, got["cs2"].CodecString, "an audio stream stays without one")

	// A later probe that reads no string (the ffprobe fallback) keeps it.
	reprobe[0].CodecString = nil
	res, err = streamRepo.RefreshProbedFields(ctx, item.ID, reprobe)
	require.NoError(t, err)
	require.Zero(t, res.Changed)
	require.Equal(t, probed, *byID()["cs1"].CodecString)

	// And a fresh scan writes it with the row.
	item2 := newTestMediaItem("csmi2", lib.ID)
	require.NoError(t, itemRepo.Create(ctx, item2))
	require.NoError(t, streamRepo.CreateBatch(ctx, []*library.MediaStream{
		{ID: "cs3", MediaItemID: item2.ID, StreamIndex: 0, StreamType: "video", Codec: "hevc", Width: &width, Height: &height, CodecString: &probed, SourceTrackID: &track},
	}))
	fresh, err := streamRepo.GetByMediaItemID(ctx, item2.ID)
	require.NoError(t, err)
	require.Len(t, fresh, 1)
	require.Equal(t, probed, *fresh[0].CodecString)
	require.Equal(t, 1, *fresh[0].SourceTrackID)
}
