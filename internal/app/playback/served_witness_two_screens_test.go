package playback_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appplayback "github.com/eveyproject/evey/internal/app/playback"
	"github.com/eveyproject/evey/internal/domain/playback"
)

// twoScreens starts a TV and a phone of one profile on one title, each from
// its own address.
func twoScreens(t *testing.T) (*appplayback.CommandService, *countingSessions) {
	t.Helper()
	ctx := context.Background()
	svc, sessions := newWitnessSvc(t)
	tv := activeSession("s-tv", "prof-1", "media-1", "")
	tv.DeviceName, tv.ClientIP = "tv", "192.0.2.10"
	phone := activeSession("s-phone", "prof-1", "media-1", "")
	phone.DeviceName, phone.ClientIP = "phone", "192.0.2.20"
	require.NoError(t, sessions.Create(ctx, tv))
	require.NoError(t, sessions.Create(ctx, phone))
	return svc, sessions
}

func sessionOf(t *testing.T, sessions *countingSessions, id string) *playback.PlaySession {
	t.Helper()
	s, err := sessions.GetByID(context.Background(), id)
	require.NoError(t, err)
	return s
}

// A heartbeat names its session: what a screen reports it decodes is written
// on that screen's session, whatever else plays the same title on the profile.
func TestHeartbeat_TwoScreensOnOneTitleEachKeepTheirOwnReport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, sessions := twoScreens(t)
	hevc := playback.Played{Source: playback.PlayedHLS, VideoCodec: "hvc1", AudioTrack: 0}
	avc := playback.Played{Source: playback.PlayedHLS, VideoCodec: "avc1", AudioTrack: 1}

	for range 3 {
		_, err := svc.Heartbeat(ctx, "s-tv", 1000, false, "", &hevc)
		require.NoError(t, err)
		_, err = svc.Heartbeat(ctx, "s-phone", 1000, false, "", &avc)
		require.NoError(t, err)

		tv, phone := sessionOf(t, sessions, "s-tv").Played, sessionOf(t, sessions, "s-phone").Played
		require.NotNil(t, tv)
		require.NotNil(t, phone)
		assert.Equal(t, "hvc1", tv.VideoCodec)
		assert.Equal(t, 0, tv.AudioTrack)
		assert.Equal(t, "avc1", phone.VideoCodec)
		assert.Equal(t, 1, phone.AudioTrack)
	}
	assert.Equal(t, int32(2), sessions.played.Load(), "an unchanged report is written once per session")
}

// The bytes of a response go to the session started from the address that
// fetched them, and a heartbeat answers with its own session's served path.
func TestRecordServedTo_TwoScreensOnOneTitleAreToldApartByAddress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, sessions := twoScreens(t)
	tvViewer := appplayback.Viewer{ProfileID: "prof-1", MediaID: "media-1", ClientIP: "192.0.2.10"}
	phoneViewer := appplayback.Viewer{ProfileID: "prof-1", MediaID: "media-1", ClientIP: "192.0.2.20"}
	hevc := playback.ServedLeg{Engine: playback.EngineMkvgo, Copy: true, Codec: "hevc"}
	h264 := playback.ServedLeg{Engine: playback.EngineFFmpeg, Codec: "h264"}

	require.NoError(t, svc.RecordServedTo(ctx, tvViewer, playback.LegVideo, hevc, false))
	require.NoError(t, svc.RecordServedTo(ctx, phoneViewer, playback.LegVideo, h264, false))

	tv, phone := sessionOf(t, sessions, "s-tv").Served.Video, sessionOf(t, sessions, "s-phone").Served.Video
	require.NotNil(t, tv)
	require.NotNil(t, phone)
	assert.Equal(t, "hevc", tv.Codec)
	assert.Equal(t, "h264", phone.Codec)

	served, err := svc.Heartbeat(ctx, "s-tv", 1000, false, "", nil)
	require.NoError(t, err)
	require.NotNil(t, served.Video)
	assert.Equal(t, "hevc", served.Video.Codec)
	served, err = svc.Heartbeat(ctx, "s-phone", 1000, false, "", nil)
	require.NoError(t, err)
	require.NotNil(t, served.Video)
	assert.Equal(t, "h264", served.Video.Codec)

	avc := playback.Played{Source: playback.PlayedHLS, VideoCodec: "avc1", AudioTrack: 1}
	require.NoError(t, svc.RecordPlayedBy(ctx, phoneViewer, avc))
	assert.Nil(t, sessionOf(t, sessions, "s-tv").Played)
	require.NotNil(t, sessionOf(t, sessions, "s-phone").Played)
}

// An observation nobody can attribute is written on no row: an address neither
// screen started from, no address at all, or one both screens share.
func TestRecordServedTo_TwoScreensNobodyCanTellApartWriteNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	leg := playback.ServedLeg{Engine: playback.EngineMkvgo, Copy: true, Codec: "hevc"}
	report := playback.Played{Source: playback.PlayedHLS, VideoCodec: "hvc1"}

	for name, ip := range map[string]string{"unknown address": "192.0.2.99", "no address": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			svc, sessions := twoScreens(t)
			v := appplayback.Viewer{ProfileID: "prof-1", MediaID: "media-1", ClientIP: ip}
			require.NoError(t, svc.RecordServedTo(ctx, v, playback.LegVideo, leg, false))
			require.NoError(t, svc.RecordPlayedBy(ctx, v, report))
			assert.Zero(t, sessions.served.Load())
			assert.Zero(t, sessions.played.Load())
		})
	}

	t.Run("one address for both", func(t *testing.T) {
		t.Parallel()
		svc, sessions := newWitnessSvc(t)
		for _, id := range []string{"s-a", "s-b"} {
			s := activeSession(id, "prof-1", "media-1", "")
			s.DeviceName, s.ClientIP = id, "192.0.2.10"
			require.NoError(t, sessions.Create(ctx, s))
		}
		v := appplayback.Viewer{ProfileID: "prof-1", MediaID: "media-1", ClientIP: "192.0.2.10"}
		require.NoError(t, svc.RecordServedTo(ctx, v, playback.LegVideo, leg, false))
		assert.Zero(t, sessions.served.Load())
	})
}

// One screen on the title: its bytes are its own, whatever address fetched
// them (a cast receiver, a proxy in between).
func TestRecordServedTo_ASingleSessionTakesTheBytesFromAnyAddress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, sessions := newWitnessSvc(t)
	s := activeSession("s-1", "prof-1", "media-1", "")
	s.ClientIP = "192.0.2.10"
	require.NoError(t, sessions.Create(ctx, s))

	v := appplayback.Viewer{ProfileID: "prof-1", MediaID: "media-1", ClientIP: "192.0.2.99"}
	require.NoError(t, svc.RecordServedTo(ctx, v, playback.LegVideo, playback.ServedLeg{Engine: playback.EngineMkvgo, Codec: "hevc"}, false))
	require.NotNil(t, sessionOf(t, sessions, "s-1").Served.Video)
}

// When one of two screens stops, the other is the only session of the title
// again and takes the bytes nobody could attribute a moment before.
func TestRecordServedTo_TheRemainingScreenIsAttributedOnceTheOtherEnded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, sessions := twoScreens(t)
	tvViewer := appplayback.Viewer{ProfileID: "prof-1", MediaID: "media-1", ClientIP: "192.0.2.10"}
	leg := playback.ServedLeg{Engine: playback.EngineMkvgo, Copy: true, Codec: "hevc"}
	require.NoError(t, svc.RecordServedTo(ctx, tvViewer, playback.LegVideo, leg, false))

	require.NoError(t, svc.StopStream(ctx, "s-tv"))
	other := playback.ServedLeg{Engine: playback.EngineFFmpeg, Codec: "h264"}
	require.NoError(t, svc.RecordServedTo(ctx, tvViewer, playback.LegVideo, other, false))
	require.NoError(t, svc.RecordServedTo(ctx, tvViewer, playback.LegVideo, other, false))

	phone := sessionOf(t, sessions, "s-phone").Served.Video
	require.NotNil(t, phone)
	assert.Equal(t, "h264", phone.Codec)
}
