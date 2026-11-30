package grpcapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	"github.com/eveyproject/evey/internal/adapters/driving/grpcapi/interceptors"
	applibrary "github.com/eveyproject/evey/internal/app/library"
	appplayback "github.com/eveyproject/evey/internal/app/playback"
	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	appuser "github.com/eveyproject/evey/internal/app/user"
	"github.com/eveyproject/evey/internal/domain/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	"github.com/eveyproject/evey/internal/domain/playback"
	pbfakes "github.com/eveyproject/evey/internal/domain/playback/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/eveyproject/evey/internal/domain/transcoding"
	"github.com/eveyproject/evey/internal/domain/user"
	userfakes "github.com/eveyproject/evey/internal/domain/user/fakes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// mustPlaybackDurationMs builds a shared.Duration for tests; failing fast
// on a negative literal keeps fixtures terse without per-call boilerplate.
func mustPlaybackDurationMs(t *testing.T, ms int64) shared.Duration {
	t.Helper()
	d, err := shared.NewDurationMs(ms)
	if err != nil {
		t.Fatalf("NewDurationMs(%d): %v", ms, err)
	}
	return d
}

func newTestPlaybackHandler() (*playbackHandler, *pbfakes.FakePlaySessionRepository, *pbfakes.FakeWatchProgressRepository, *libfakes.FakeMediaItemQueryRepo, *userfakes.FakeProfileRepository, *libfakes.FakeMediaStreamRepository) {
	progressRepo := pbfakes.NewFakeWatchProgressRepository()
	sessionRepo := pbfakes.NewFakePlaySessionRepository()
	userRepo := userfakes.NewFakeUserRepository()
	profileRepo := userfakes.NewFakeProfileRepository()
	eventBus := sharedfakes.NewFakeEventBus()

	userRepo.Create(context.Background(), &user.User{
		ID:       "user-1",
		Username: "admin",
		IsAdmin:  true,
		Enabled:  true,
	})
	profileRepo.Create(context.Background(), &user.Profile{
		ID:     "profile-1",
		UserID: "user-1",
		Name:   "Default",
	})

	cmdSvc := appplayback.NewCommandService(progressRepo, sessionRepo, sessionRepo, userRepo, profileRepo, eventBus)
	querySvc := appplayback.NewQueryService(progressRepo, sessionRepo)

	mediaQueryRepo := libfakes.NewFakeMediaItemQueryRepo()
	streamRepo := libfakes.NewFakeMediaStreamRepository()
	searchIdx := libfakes.NewFakeSearchIndex()
	libQueryRepo := libfakes.NewFakeLibraryQueryRepo()
	libQuerySvc := applibrary.NewQueryService(libQueryRepo, mediaQueryRepo, streamRepo, searchIdx)

	apiKeyRepo := userfakes.NewFakeAPIKeyRepository()
	inviteRepo := userfakes.NewFakeInviteLinkRepository()
	qcRepo := userfakes.NewFakeQuickConnectRepository()
	userQuery := appuser.NewQueryService(userRepo, profileRepo, apiKeyRepo, inviteRepo, qcRepo)

	h := &playbackHandler{
		cmd:        cmdSvc,
		query:      querySvc,
		librarySvc: libQuerySvc,
		userQuery:  userQuery,
		userAccess: newPermissiveTestUserAccess(),
	}
	return h, sessionRepo, progressRepo, mediaQueryRepo, profileRepo, streamRepo
}

func pbAdminCtx() context.Context {
	return interceptors.ContextWithClaims(context.Background(), &user.Claims{
		UserID:    "user-1",
		Username:  "admin",
		IsAdmin:   true,
		ProfileID: "profile-1",
	})
}

// pbUserCtx is a non-admin caller bound to profileID - used to prove the
// per-session ownership guards (a regular user cannot touch another profile's
// session). Non-admin is required: the guards are bypassed for admins.
func pbUserCtx(userID, profileID string) context.Context {
	return interceptors.ContextWithClaims(context.Background(), &user.Claims{
		UserID:    userID,
		Username:  "viewer",
		IsAdmin:   false,
		ProfileID: profileID,
	})
}

func TestPlaybackHandler_StartStream(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	resp, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-1",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
		DeviceName:  "Firefox",
		ClientName:  "Web",
	})

	require.NoError(t, err)
	assert.NotEmpty(t, resp.Id)
	assert.Equal(t, "profile-1", resp.ProfileId)
	assert.Equal(t, "mi-1", resp.MediaItemId)
}

func TestPlaybackHandler_StartStream_StampsServedBitrate(t *testing.T) {
	h, sessionRepo, _, mediaQuery, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	mediaQuery.Seed(&library.MediaItem{ID: "mi-srv", Title: "X", Type: "movie", File: &library.MediaFile{Bitrate: 20_000_000}})

	resp, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId:      "mi-srv",
		PlayMethod:       eveyv1.PlayMethod_PLAY_METHOD_TRANSCODE,
		DeviceName:       "Firefox",
		ServedBitrateBps: 4_192_000,
	})
	require.NoError(t, err)
	stored, err := sessionRepo.GetByID(context.Background(), resp.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(4_192_000), stored.BandwidthBps, "the client-reported served bitrate is stamped, not the 20 Mbps source")
}

// The start's method, decisions and codecs are the client's echo of a
// verdict, and a verdict is not what is served: the session names no method
// and no codec until the served witness sees bytes go out.
func TestPlaybackHandler_StartStream_DoesNotRecordTheClientsVerdict(t *testing.T) {
	h, sessionRepo, _, _, _, _ := newTestPlaybackHandler()
	resp, err := h.StartStream(pbAdminCtx(), &eveyv1.StartStreamRequest{
		MediaItemId:   "mi-1",
		PlayMethod:    eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
		VideoDecision: "copy",
		AudioDecision: "copy",
		VideoCodec:    "h264",
		AudioCodec:    "mp3",
		Resolution:    "1080p",
	})
	require.NoError(t, err)
	stored, err := sessionRepo.GetByID(context.Background(), resp.Id)
	require.NoError(t, err)
	assert.Empty(t, stored.PlayMethod)
	assert.Empty(t, stored.VideoCodec)
	assert.Empty(t, stored.AudioCodec)
	assert.Empty(t, stored.Resolution)
	assert.Nil(t, stored.Served.Video)
	assert.Nil(t, stored.Served.Audio)
}

func TestPlaybackHandler_StartStream_FallsBackToSourceBitrate(t *testing.T) {
	h, sessionRepo, _, mediaQuery, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	mediaQuery.Seed(&library.MediaItem{ID: "mi-src", Title: "X", Type: "movie", File: &library.MediaFile{Bitrate: 8_000_000}})

	resp, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-src",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
		DeviceName:  "Firefox",
		// no ServedBitrateBps → older client → fall back to source bitrate
	})
	require.NoError(t, err)
	stored, err := sessionRepo.GetByID(context.Background(), resp.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(8_000_000), stored.BandwidthBps, "absent served bitrate falls back to source")
}

func TestPlaybackHandler_StartStream_Unauthenticated(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()

	_, err := h.StartStream(context.Background(), &eveyv1.StartStreamRequest{
		MediaItemId: "mi-1",
	})

	require.Error(t, err)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestPlaybackHandler_StopStream(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	startResp, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-1",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
		DeviceName:  "Firefox",
	})
	require.NoError(t, err)

	_, err = h.StopStream(ctx, &eveyv1.StopStreamRequest{SessionId: startResp.Id})
	require.NoError(t, err)
}

// TestPlaybackHandler_StopStream_KeepsTranscodeWhileOtherTabActive locks in the
// multi-tab fix: closing ONE of two tabs on the same film must not tear down the
// shared transcode the other tab is still consuming. lastActiveStreamForMedia
// gates the (forceful) RemoveSession so it only fires when this was the LAST
// active stream for the media.
func TestPlaybackHandler_StopStream_KeepsTranscodeWhileOtherTabActive(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	// Two tabs on the SAME media → two active sessions.
	s1, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{MediaItemId: "mi-1", DeviceName: "tab1"})
	require.NoError(t, err)
	s2, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{MediaItemId: "mi-1", DeviceName: "tab2"})
	require.NoError(t, err)

	// Closing tab2 while tab1 is still active is NOT the last stream → keep the transcode.
	assert.False(t, h.lastActiveStreamForMedia(ctx, "mi-1", s2.Id),
		"another tab is still streaming mi-1 - the shared transcode must NOT be removed")

	// Stop tab2 (marks it ended); only tab1 remains active.
	_, err = h.StopStream(ctx, &eveyv1.StopStreamRequest{SessionId: s2.Id})
	require.NoError(t, err)

	// Closing tab1 now IS the last stream → the transcode may be torn down.
	assert.True(t, h.lastActiveStreamForMedia(ctx, "mi-1", s1.Id),
		"the last remaining tab closing IS the last stream - the transcode may be removed")
}

func TestPlaybackHandler_ReportProgress(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	startResp, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-1",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
		DeviceName:  "Firefox",
	})
	require.NoError(t, err)

	_, err = h.ReportProgress(ctx, &eveyv1.ReportProgressRequest{
		SessionId:  startResp.Id,
		PositionMs: 60000,
	})
	require.NoError(t, err)

	wp, err := h.GetWatchProgress(ctx, &eveyv1.GetWatchProgressRequest{
		MediaItemId: "mi-1",
	})
	require.NoError(t, err)
	assert.Equal(t, int64(60000), wp.PositionMs)
}

// The heartbeat carries both witnesses: the player's report of what it
// decodes goes up onto the session, what the server sent comes back down -
// the player's panel reads the same served path the admin pages do.
func TestPlaybackHandler_ReportProgress_CarriesPlayedUpAndServedDown(t *testing.T) {
	h, sessionRepo, _, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	startResp, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{MediaItemId: "mi-1", DeviceName: "Firefox"})
	require.NoError(t, err)

	// Nothing served yet: nothing comes back.
	resp, err := h.ReportProgress(ctx, &eveyv1.ReportProgressRequest{SessionId: startResp.Id, PositionMs: 1000})
	require.NoError(t, err)
	assert.Nil(t, resp.ServedVideo)
	assert.Nil(t, resp.ServedAudio)

	// The served witness saw an MP3 track encoded to AAC go out.
	audio := playback.ServedLeg{Engine: playback.EngineFFmpeg, Track: 1, Codec: "aac", SourceCodec: "mp3"}
	require.NoError(t, h.cmd.RecordServed(ctx, "profile-1", "mi-1", playback.LegAudio, audio))

	resp, err = h.ReportProgress(ctx, &eveyv1.ReportProgressRequest{
		SessionId: startResp.Id, PositionMs: 4000,
		Played: &eveyv1.PlayedState{Source: "hls", AudioTrack: 1, AudioCodec: "mp4a.40.2", AudioDecoder: "native"},
	})
	require.NoError(t, err)
	require.NotNil(t, resp.ServedAudio)
	assert.Equal(t, int32(1), resp.ServedAudio.Track)
	assert.Equal(t, "mp3", resp.ServedAudio.SourceCodec)

	stored, err := sessionRepo.GetByID(context.Background(), startResp.Id)
	require.NoError(t, err)
	require.NotNil(t, stored.Played)
	assert.Equal(t, 1, stored.Played.AudioTrack)
	assert.Equal(t, "mp4a.40.2", stored.Played.AudioCodec)

	// A report outside the vocabulary is dropped; the tick still counts.
	_, err = h.ReportProgress(ctx, &eveyv1.ReportProgressRequest{
		SessionId: startResp.Id, PositionMs: 7000,
		Played: &eveyv1.PlayedState{Source: "somewhere", AudioTrack: 0},
	})
	require.NoError(t, err)
	stored, err = sessionRepo.GetByID(context.Background(), startResp.Id)
	require.NoError(t, err)
	assert.Equal(t, 1, stored.Played.AudioTrack)
	assert.Equal(t, int64(7000), stored.Position.Milliseconds())
}

// TestPlaybackHandler_StopStream_IDOR_OtherProfileDenied locks in the ownership
// guard: a non-admin profile must not be able to stop another profile's session.
func TestPlaybackHandler_StopStream_IDOR_OtherProfileDenied(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()

	// profile-1 owns the session.
	startResp, err := h.StartStream(pbAdminCtx(), &eveyv1.StartStreamRequest{
		MediaItemId: "mi-1",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
		DeviceName:  "Firefox",
	})
	require.NoError(t, err)

	// profile-2 (a different, non-admin user) tries to stop it → PermissionDenied.
	_, err = h.StopStream(pbUserCtx("user-2", "profile-2"), &eveyv1.StopStreamRequest{SessionId: startResp.Id})
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))

	// The session must still be stoppable by its owner afterwards.
	_, err = h.StopStream(pbAdminCtx(), &eveyv1.StopStreamRequest{SessionId: startResp.Id})
	require.NoError(t, err)
}

// TestPlaybackHandler_ReportProgress_IDOR_OtherProfileDenied locks in the
// ownership guard on progress reporting (a non-admin cannot write progress onto
// another profile's session).
func TestPlaybackHandler_ReportProgress_IDOR_OtherProfileDenied(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()

	startResp, err := h.StartStream(pbAdminCtx(), &eveyv1.StartStreamRequest{
		MediaItemId: "mi-1",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
		DeviceName:  "Firefox",
	})
	require.NoError(t, err)

	_, err = h.ReportProgress(pbUserCtx("user-2", "profile-2"), &eveyv1.ReportProgressRequest{
		SessionId:  startResp.Id,
		PositionMs: 60000,
	})
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestPlaybackHandler_GetWatchProgress_Exists(t *testing.T) {
	h, _, progressRepo, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID:           "wp-1",
		ProfileID:    "profile-1",
		MediaItemID:  "mi-1",
		Position:     mustPlaybackDurationMs(t, 45000),
		Completed:    false,
		LastPlayedAt: time.Now(),
	})

	wp, err := h.GetWatchProgress(ctx, &eveyv1.GetWatchProgressRequest{
		MediaItemId: "mi-1",
	})

	require.NoError(t, err)
	assert.Equal(t, int64(45000), wp.PositionMs)
	assert.Equal(t, "mi-1", wp.MediaItemId)
	assert.False(t, wp.Played)
}

func TestPlaybackHandler_GetResumeItems(t *testing.T) {
	h, _, progressRepo, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID:           "wp-1",
		ProfileID:    "profile-1",
		MediaItemID:  "mi-1",
		Position:     mustPlaybackDurationMs(t, 30000),
		Completed:    false,
		LastPlayedAt: time.Now(),
	})

	resp, err := h.GetResumeItems(ctx, &eveyv1.GetResumeItemsRequest{Limit: 10})

	require.NoError(t, err)
	require.Len(t, resp.Progress, 1)
	assert.Equal(t, "mi-1", resp.Progress[0].MediaItemId)
	assert.Equal(t, int64(30000), resp.Progress[0].PositionMs)
}

func TestPlaybackHandler_MarkAsWatched(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	_, err := h.MarkAsWatched(ctx, &eveyv1.MarkAsWatchedRequest{
		MediaItemId: "mi-1",
	})
	require.NoError(t, err)

	wp, err := h.GetWatchProgress(ctx, &eveyv1.GetWatchProgressRequest{
		MediaItemId: "mi-1",
	})
	require.NoError(t, err)
	assert.True(t, wp.Played)
}

func TestPlaybackHandler_MarkAsUnwatched(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	_, err := h.MarkAsWatched(ctx, &eveyv1.MarkAsWatchedRequest{MediaItemId: "mi-1"})
	require.NoError(t, err)

	_, err = h.MarkAsUnwatched(ctx, &eveyv1.MarkAsUnwatchedRequest{MediaItemId: "mi-1"})
	require.NoError(t, err)

	wp, err := h.GetWatchProgress(ctx, &eveyv1.GetWatchProgressRequest{MediaItemId: "mi-1"})
	require.NoError(t, err)
	assert.False(t, wp.Played)
}

func TestPlaybackHandler_GetStreamInfo(t *testing.T) {
	h, _, _, mediaQuery, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-1",
		Title: "Test Movie",
		Type:  "movie",
		File:  &library.MediaFile{ContainerFormat: "mp4"},
	})

	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-1"})

	require.NoError(t, err)
	assert.Equal(t, "mi-1", resp.MediaItemId)
	assert.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY, resp.PlayMethod)
	assert.Contains(t, resp.DirectPlayUrl, "mi-1")
}

// GetStreamInfo must hide a parental-blocked item exactly like StartStream:
// returning stream metadata/URLs (or anything other than NotFound) would let a
// kids profile harvest an adult item's existence and codecs by media ID.
func TestPlaybackHandler_GetStreamInfo_ParentalBlocked_NotFound(t *testing.T) {
	h, _, _, mediaQuery, profileRepo, _ := newTestPlaybackHandler()

	profileRepo.Update(context.Background(), &user.Profile{
		ID:     "profile-1",
		UserID: "user-1",
		Name:   "Kid",
		IsKids: true,
		Parental: &user.ParentalSettings{
			MaxAge:  new(10),
			Enabled: true,
		},
	})
	mediaQuery.Seed(&library.MediaItem{
		ID:             "mi-r",
		Title:          "R-Rated Movie",
		Type:           "movie",
		File:           &library.MediaFile{ContainerFormat: "mp4"},
		Classification: &library.MediaClassification{OfficialRating: "R"},
	})

	// Non-admin on purpose: an admin is exempt from the parental gate
	// (resolveParentalFilterFromUserQuery), so an admin ctx here would assert
	// the opposite of the intended rule. The rule under test is "a KIDS
	// profile is blocked".
	ctx := pbUserCtx("user-1", "profile-1")
	_, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-r"})

	require.Error(t, err)
	assert.Equal(t, codes.NotFound, status.Code(err))
}

func TestPlaybackHandler_StartStream_ParentalBlocked(t *testing.T) {
	h, _, _, mediaQuery, profileRepo, _ := newTestPlaybackHandler()

	profileRepo.Update(context.Background(), &user.Profile{
		ID:     "profile-1",
		UserID: "user-1",
		Name:   "Kid",
		IsKids: true,
		Parental: &user.ParentalSettings{
			MaxAge:  intPtr(10),
			Enabled: true,
		},
	})
	mediaQuery.Seed(&library.MediaItem{
		ID:             "mi-r",
		Title:          "R-Rated Movie",
		Type:           "movie",
		Classification: &library.MediaClassification{OfficialRating: "R"},
	})

	// Non-admin on purpose: an admin is exempt from the parental gate
	// (resolveParentalFilterFromUserQuery), so an admin ctx here would assert
	// the opposite of the intended rule. The rule under test is "a KIDS
	// profile is blocked".
	ctx := pbUserCtx("user-1", "profile-1")
	_, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-r",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
	})

	require.Error(t, err)
	// Parental block returns NotFound (hide existence), not PermissionDenied.
	assert.Equal(t, codes.NotFound, status.Code(err))
	assert.Contains(t, status.Convert(err).Message(), "not_found")
}

func TestPlaybackHandler_StartStream_ParentalBlocked_ForeignCertOnly(t *testing.T) {
	h, _, _, mediaQuery, profileRepo, _ := newTestPlaybackHandler()

	profileRepo.Update(context.Background(), &user.Profile{
		ID:     "profile-1",
		UserID: "user-1",
		Name:   "Kid",
		Region: new("FR"),
		IsKids: true,
		Parental: &user.ParentalSettings{
			MaxAge:  new(10),
			Enabled: true,
		},
	})
	// Adult rating present only as a foreign cert (US: R), no FR cert and no
	// OfficialRating. The old single-country permissive check let this through at
	// StartStream while browse blocked it (worst-case). Must now be blocked too.
	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-foreign",
		Title: "Foreign-cert Adult Movie",
		Type:  "movie",
		Classification: &library.MediaClassification{
			CertificationsByCountry: map[string]string{"US": "R"},
		},
	})

	// Non-admin on purpose: an admin is exempt from the parental gate
	// (resolveParentalFilterFromUserQuery), so an admin ctx here would assert
	// the opposite of the intended rule. The rule under test is "a KIDS
	// profile is blocked".
	ctx := pbUserCtx("user-1", "profile-1")
	_, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-foreign",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
	})

	require.Error(t, err)
	// Parental block returns NotFound (hide existence), not PermissionDenied.
	assert.Equal(t, codes.NotFound, status.Code(err))
	assert.Contains(t, status.Convert(err).Message(), "not_found")
}

func TestPlaybackHandler_StartStream_ParentalAllowed(t *testing.T) {
	h, _, _, mediaQuery, profileRepo, _ := newTestPlaybackHandler()

	profileRepo.Update(context.Background(), &user.Profile{
		ID:     "profile-1",
		UserID: "user-1",
		Name:   "Kid",
		IsKids: true,
		Parental: &user.ParentalSettings{
			MaxAge:  intPtr(13),
			Enabled: true,
		},
	})
	mediaQuery.Seed(&library.MediaItem{
		ID:             "mi-pg",
		Title:          "PG Movie",
		Type:           "movie",
		Classification: &library.MediaClassification{OfficialRating: "PG"},
	})

	ctx := pbAdminCtx()
	resp, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-pg",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
	})

	require.NoError(t, err)
	assert.NotEmpty(t, resp.Id)
}

func TestPlaybackHandler_StartStream_ParentalDisabled(t *testing.T) {
	h, _, _, mediaQuery, profileRepo, _ := newTestPlaybackHandler()

	profileRepo.Update(context.Background(), &user.Profile{
		ID:     "profile-1",
		UserID: "user-1",
		Name:   "Default",
		Parental: &user.ParentalSettings{
			MaxAge:  intPtr(10),
			Enabled: false,
		},
	})
	mediaQuery.Seed(&library.MediaItem{
		ID:             "mi-r2",
		Title:          "R-Rated Movie 2",
		Type:           "movie",
		Classification: &library.MediaClassification{OfficialRating: "R"},
	})

	ctx := pbAdminCtx()
	resp, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-r2",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
	})

	require.NoError(t, err)
	assert.NotEmpty(t, resp.Id)
}

func TestPlaybackHandler_StartStream_ParentalBlockedTag(t *testing.T) {
	h, _, _, mediaQuery, profileRepo, _ := newTestPlaybackHandler()

	profileRepo.Update(context.Background(), &user.Profile{
		ID:     "profile-1",
		UserID: "user-1",
		Name:   "Kid",
		IsKids: true,
		Parental: &user.ParentalSettings{
			BlockedTags: []string{"violence"},
			Enabled:     true,
		},
	})
	mediaQuery.Seed(&library.MediaItem{
		ID:      "mi-v",
		Title:   "Violent Movie",
		Type:    "movie",
		Catalog: &library.MediaCatalog{Tags: []string{"Violence", "Action"}},
	})

	// Non-admin on purpose: an admin is exempt from the parental gate
	// (resolveParentalFilterFromUserQuery), so an admin ctx here would assert
	// the opposite of the intended rule. The rule under test is "a KIDS
	// profile is blocked".
	ctx := pbUserCtx("user-1", "profile-1")
	_, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-v",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
	})

	require.Error(t, err)
	// Parental block returns NotFound (hide existence), not PermissionDenied.
	assert.Equal(t, codes.NotFound, status.Code(err))
	assert.Contains(t, status.Convert(err).Message(), "not_found")
}

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

// newTestPlaybackHandlerWithAccess builds a playbackHandler that has a real
// userAccess service wired in (unlike newTestPlaybackHandler which leaves it
// nil). This makes requireMediaAccess exercise the actual library-access check
// instead of short-circuiting via the "userAccess == nil" guard.
func newTestPlaybackHandlerWithAccess() (*playbackHandler, *libfakes.FakeMediaItemQueryRepo, *libfakes.FakeMediaStreamRepository, *userfakes.FakeLibraryAccessRepository) {
	progressRepo := pbfakes.NewFakeWatchProgressRepository()
	sessionRepo := pbfakes.NewFakePlaySessionRepository()
	userRepo := userfakes.NewFakeUserRepository()
	profileRepo := userfakes.NewFakeProfileRepository()
	eventBus := sharedfakes.NewFakeEventBus()

	userRepo.Create(context.Background(), &user.User{
		ID:       "user-2",
		Username: "viewer",
		IsAdmin:  false,
		Enabled:  true,
	})
	profileRepo.Create(context.Background(), &user.Profile{
		ID:     "profile-2",
		UserID: "user-2",
		Name:   "Default",
	})

	cmdSvc := appplayback.NewCommandService(progressRepo, sessionRepo, sessionRepo, userRepo, profileRepo, eventBus)
	querySvc := appplayback.NewQueryService(progressRepo, sessionRepo)

	mediaQueryRepo := libfakes.NewFakeMediaItemQueryRepo()
	streamRepo := libfakes.NewFakeMediaStreamRepository()
	searchIdx := libfakes.NewFakeSearchIndex()
	libQueryRepo := libfakes.NewFakeLibraryQueryRepo()
	libQuerySvc := applibrary.NewQueryService(libQueryRepo, mediaQueryRepo, streamRepo, searchIdx)

	apiKeyRepo := userfakes.NewFakeAPIKeyRepository()
	inviteRepo := userfakes.NewFakeInviteLinkRepository()
	qcRepo := userfakes.NewFakeQuickConnectRepository()
	libraryAccess := userfakes.NewFakeLibraryAccessRepository()
	userAccess := appuser.NewAccessService(
		userRepo, apiKeyRepo, inviteRepo, qcRepo,
		userfakes.NewFakePasswordHasher(), eventBus,
		appuser.WithLibraryAccess(libraryAccess),
	)
	userQuery := appuser.NewQueryService(userRepo, profileRepo, apiKeyRepo, inviteRepo, qcRepo)

	h := &playbackHandler{
		cmd:        cmdSvc,
		query:      querySvc,
		librarySvc: libQuerySvc,
		userQuery:  userQuery,
		userAccess: userAccess,
	}
	return h, mediaQueryRepo, streamRepo, libraryAccess
}

func TestGetStreamInfo_AudioCodecsWired(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	h.decider = copyRungDecider()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-audio",
		Title: "DTS Movie",
		Type:  "movie",
		File:  &library.MediaFile{ContainerFormat: "mp4"},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-audio", StreamType: "video", Codec: "h264", Profile: "High", Level: new(40), Keyframes: copyRungKeyframes, Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-audio", StreamType: "audio", Codec: "dts", Channels: intPtr(6), IsDefault: true},
	})

	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId:          "mi-audio",
		SupportedAudioCodecs: []string{"aac", "mp3"},
	})

	require.NoError(t, err)
	assert.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_TRANSCODE, resp.PlayMethod)
	assert.Contains(t, resp.TranscodeReasons, "audio_codec_unsupported")
	assert.Equal(t, "transcode", resp.AudioDecision)
	assert.Equal(t, "copy", resp.VideoDecision)
}

func TestGetStreamInfo_AudioCodecsDirectPlay(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-dp",
		Title: "AAC Movie",
		Type:  "movie",
		File:  &library.MediaFile{ContainerFormat: "mp4"},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-dp", StreamType: "video", Codec: "h264", Width: intPtr(1920), Height: intPtr(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-dp", StreamType: "audio", Codec: "aac", Channels: intPtr(2), IsDefault: true},
	})

	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId:          "mi-dp",
		SupportedAudioCodecs: []string{"aac", "opus"},
	})

	require.NoError(t, err)
	assert.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY, resp.PlayMethod)
	assert.Empty(t, resp.TranscodeReasons)
	assert.Equal(t, "copy", resp.AudioDecision)
	assert.Equal(t, "copy", resp.VideoDecision)
}

// A copy-eligible video/audio pair in a browser-incompatible container (MKV)
// must resolve to direct_stream and be routed to the HLS master so the copy
// rung can repackage it - NOT to the raw /stream byte-server, which would hand
// the client an undecodable MKV. Regression guard for the formerly no-op
// direct_stream branch (it returned DirectPlayUrl=/stream).
func TestGetStreamInfo_DirectStream_RoutesToHLS(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	h.decider = copyRungDecider()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-ds",
		Title: "Remux Movie",
		Type:  "movie",
		File:  &library.MediaFile{ContainerFormat: "mkv"},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-ds", StreamType: "video", Codec: "h264", Profile: "High", Level: new(40), Keyframes: copyRungKeyframes, Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-ds", StreamType: "audio", Codec: "aac", Channels: new(2), IsDefault: true},
	})

	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-ds"})

	require.NoError(t, err)
	assert.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_DIRECT_STREAM, resp.PlayMethod)
	assert.Equal(t, "copy", resp.VideoDecision)
	assert.Equal(t, "copy", resp.AudioDecision)
	// The fix: HLS master, not the raw byte-server. DirectPlayUrl must be empty
	// so no client falls back to serving the undecodable original container.
	assert.Contains(t, resp.TranscodeUrl, "mi-ds")
	assert.Contains(t, resp.TranscodeUrl, "hls/master.m3u8")
	assert.Empty(t, resp.DirectPlayUrl)
}

// B6(b): GetStreamInfo must honor the client's pre-selected tracks (absolute
// probed indices). A selected PGS subtitle forces the burn-in transcode -
// advertising direct_play would silently drop the subtitle (bitmap subs can't
// be sidecar'd as text).
func TestGetStreamInfo_SelectedBitmapSubtitleForcesBurnIn(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-pgs",
		Title: "PGS Movie",
		Type:  "movie",
		File:  &library.MediaFile{ContainerFormat: "mp4"},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-pgs", StreamIndex: 0, StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-pgs", StreamIndex: 1, StreamType: "audio", Codec: "aac", Channels: new(2), IsDefault: true},
		{MediaItemID: "mi-pgs", StreamIndex: 2, StreamType: "subtitle", Codec: "subrip"},
		{MediaItemID: "mi-pgs", StreamIndex: 3, StreamType: "subtitle", Codec: "hdmv_pgs_subtitle"},
	})

	// Without a selection: direct play (the sub doesn't block anything).
	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-pgs"})
	require.NoError(t, err)
	assert.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY, resp.PlayMethod)

	// PGS selected (absolute index 3 → subtitle-relative 1): burn-in transcode.
	resp, err = h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId:         "mi-pgs",
		SubtitleStreamIndex: 3,
	})
	require.NoError(t, err)
	assert.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_TRANSCODE, resp.PlayMethod)
	assert.Contains(t, resp.TranscodeReasons, "subtitle_burn_in")
	assert.Equal(t, "transcode", resp.VideoDecision)

	// Text sub selected (absolute 2): sidecar-deliverable, still direct play.
	resp, err = h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId:         "mi-pgs",
		SubtitleStreamIndex: 2,
	})
	require.NoError(t, err)
	assert.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY, resp.PlayMethod)
}

// B6(b) audio side: the decision judges the SELECTED audio track, not the
// container default - the gRPC mirror of the HLS-side fix (default DTS +
// selected AAC = copy; default AAC + selected DTS = transcode).
func TestGetStreamInfo_SelectedAudioTrackJudged(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-sel-audio",
		Title: "Dual Audio Movie",
		Type:  "movie",
		File:  &library.MediaFile{ContainerFormat: "mp4"},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-sel-audio", StreamIndex: 0, StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-sel-audio", StreamIndex: 1, StreamType: "audio", Codec: "dts", Channels: new(6), IsDefault: true},
		{MediaItemID: "mi-sel-audio", StreamIndex: 2, StreamType: "audio", Codec: "aac", Channels: new(2)},
	})

	// Default (DTS) judged without a selection → audio transcode.
	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId:          "mi-sel-audio",
		SupportedAudioCodecs: []string{"aac", "mp3"},
	})
	require.NoError(t, err)
	assert.Equal(t, "transcode", resp.AudioDecision)

	// AAC track selected (absolute 2 → audio-relative 1) → audio copy.
	resp, err = h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId:          "mi-sel-audio",
		SupportedAudioCodecs: []string{"aac", "mp3"},
		AudioStreamIndex:     2,
	})
	require.NoError(t, err)
	assert.Equal(t, "copy", resp.AudioDecision)

	// Unknown index → ignored, default-track behaviour.
	resp, err = h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId:          "mi-sel-audio",
		SupportedAudioCodecs: []string{"aac", "mp3"},
		AudioStreamIndex:     99,
	})
	require.NoError(t, err)
	assert.Equal(t, "transcode", resp.AudioDecision)
}

func TestPlaybackHandler_GetWatchHistory(t *testing.T) {
	h, _, progressRepo, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-1", ProfileID: "profile-1", MediaItemID: "mi-1",
		Position: mustPlaybackDurationMs(t, 30000), LastPlayedAt: time.Now(),
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-2", ProfileID: "profile-1", MediaItemID: "mi-2",
		Position: mustPlaybackDurationMs(t, 60000), LastPlayedAt: time.Now(),
	})

	resp, err := h.GetWatchHistory(ctx, &eveyv1.GetWatchHistoryRequest{Limit: 10})

	require.NoError(t, err)
	assert.Len(t, resp.Items, 2)
}

func TestPlaybackHandler_GetWatchHistory_EnrichesEpisodeLabel(t *testing.T) {
	h, _, progressRepo, mediaRepo, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	// episode -> season -> series hierarchy; season/episode numbers via IndexNumber.
	seasonNum, epNum := 2, 5
	mediaRepo.Seed(&library.MediaItem{ID: "series-1", Type: library.Series, Title: "Some Series"})
	mediaRepo.Seed(&library.MediaItem{ID: "season-1", Type: library.Season, ParentID: "series-1", IndexNumber: &seasonNum})
	mediaRepo.Seed(&library.MediaItem{ID: "ep-1", Type: library.Episode, ParentID: "season-1", Title: "Some Episode", IndexNumber: &epNum})
	mediaRepo.Seed(&library.MediaItem{ID: "movie-1", Type: library.MovieItem, Title: "Some Movie"})

	progressRepo.Upsert(context.Background(), &playback.WatchProgress{ID: "wp-ep", ProfileID: "profile-1", MediaItemID: "ep-1", Position: mustPlaybackDurationMs(t, 30000), LastPlayedAt: time.Now()})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{ID: "wp-mov", ProfileID: "profile-1", MediaItemID: "movie-1", Position: mustPlaybackDurationMs(t, 30000), LastPlayedAt: time.Now().Add(-time.Minute)})

	resp, err := h.GetWatchHistory(ctx, &eveyv1.GetWatchHistoryRequest{Limit: 10})
	require.NoError(t, err)
	require.Len(t, resp.Items, 2)

	byID := map[string]*eveyv1.WatchProgress{}
	for _, it := range resp.Items {
		byID[it.MediaItemId] = it
	}
	ep := byID["ep-1"]
	require.NotNil(t, ep)
	assert.Equal(t, "Some Episode", ep.Title)
	assert.Equal(t, "episode", ep.MediaType)
	assert.Equal(t, int32(5), ep.IndexNumber)
	assert.Equal(t, int32(2), ep.ParentIndexNumber)
	assert.Equal(t, "Some Series", ep.SeriesTitle)

	mov := byID["movie-1"]
	require.NotNil(t, mov)
	assert.Equal(t, "Some Movie", mov.Title)
	assert.Equal(t, "movie", mov.MediaType)
	assert.Empty(t, mov.SeriesTitle)
}

// A progress row stores where the viewer stopped; how long the film is only
// the media item knows - and no handler ever filled duration_ms or
// percent_complete, so every client's history line and progress bar sat on
// zero (found on mobile, true of web and TV too).
func TestPlaybackHandler_GetWatchHistory_FillsDurationAndPercent(t *testing.T) {
	h, _, progressRepo, mediaRepo, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	dur, err := shared.NewDurationMs(120_000)
	require.NoError(t, err)
	mediaRepo.Seed(&library.MediaItem{
		ID: "mi-dur", Type: library.MovieItem, Title: "Some Movie",
		File: &library.MediaFile{Path: "/f.mkv", Duration: dur},
	})
	mediaRepo.Seed(&library.MediaItem{ID: "mi-nofile", Type: library.MovieItem, Title: "Lost Media"})
	mediaRepo.Seed(&library.MediaItem{
		ID: "mi-over", Type: library.MovieItem, Title: "Short Header",
		File: &library.MediaFile{Path: "/g.mkv", Duration: dur},
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-dur", ProfileID: "profile-1", MediaItemID: "mi-dur",
		Position: mustPlaybackDurationMs(t, 30_000), LastPlayedAt: time.Now(),
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-nofile", ProfileID: "profile-1", MediaItemID: "mi-nofile",
		Position: mustPlaybackDurationMs(t, 10_000), LastPlayedAt: time.Now().Add(-time.Minute),
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-over", ProfileID: "profile-1", MediaItemID: "mi-over",
		Position: mustPlaybackDurationMs(t, 130_000), LastPlayedAt: time.Now().Add(-2 * time.Minute),
	})

	resp, err := h.GetWatchHistory(ctx, &eveyv1.GetWatchHistoryRequest{Limit: 10})
	require.NoError(t, err)
	require.Len(t, resp.Items, 3)
	byID := map[string]*eveyv1.WatchProgress{}
	for _, it := range resp.Items {
		byID[it.MediaItemId] = it
	}
	require.NotNil(t, byID["mi-dur"])
	assert.Equal(t, int64(120_000), byID["mi-dur"].DurationMs)
	assert.InDelta(t, 25.0, byID["mi-dur"].PercentComplete, 0.01)
	// No file, no declared length: the fields stay honestly at zero.
	require.NotNil(t, byID["mi-nofile"])
	assert.Zero(t, byID["mi-nofile"].DurationMs)
	assert.Zero(t, byID["mi-nofile"].PercentComplete)
	// A position past a short-header's declared length clamps at 100, not 108.
	require.NotNil(t, byID["mi-over"])
	assert.InDelta(t, 100.0, byID["mi-over"].PercentComplete, 0.01)
}

func TestPlaybackHandler_GetResumeItems_FillsDurationAndPercent(t *testing.T) {
	h, _, progressRepo, mediaRepo, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	dur, err := shared.NewDurationMs(200_000)
	require.NoError(t, err)
	mediaRepo.Seed(&library.MediaItem{
		ID: "mi-r1", Type: library.MovieItem, Title: "Film",
		File: &library.MediaFile{Path: "/f.mkv", Duration: dur},
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-r1", ProfileID: "profile-1", MediaItemID: "mi-r1",
		Position: mustPlaybackDurationMs(t, 50_000), LastPlayedAt: time.Now(),
	})

	resp, err := h.GetResumeItems(ctx, &eveyv1.GetResumeItemsRequest{Limit: 10})
	require.NoError(t, err)
	require.Len(t, resp.Progress, 1)
	assert.Equal(t, int64(200_000), resp.Progress[0].DurationMs)
	assert.InDelta(t, 25.0, resp.Progress[0].PercentComplete, 0.01)
}

func TestPlaybackHandler_GetWatchProgress_FillsDurationAndPercent(t *testing.T) {
	h, _, progressRepo, mediaRepo, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	dur, err := shared.NewDurationMs(100_000)
	require.NoError(t, err)
	mediaRepo.Seed(&library.MediaItem{
		ID: "mi-p1", Type: library.MovieItem, Title: "Film",
		File: &library.MediaFile{Path: "/f.mkv", Duration: dur},
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-p1", ProfileID: "profile-1", MediaItemID: "mi-p1",
		Position: mustPlaybackDurationMs(t, 75_000), LastPlayedAt: time.Now(),
	})

	wp, err := h.GetWatchProgress(ctx, &eveyv1.GetWatchProgressRequest{MediaItemId: "mi-p1"})
	require.NoError(t, err)
	assert.Equal(t, int64(100_000), wp.DurationMs)
	assert.InDelta(t, 75.0, wp.PercentComplete, 0.01)
}

func TestPlaybackHandler_GetWatchHistory_Unauthenticated(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	_, err := h.GetWatchHistory(context.Background(), &eveyv1.GetWatchHistoryRequest{})
	require.Error(t, err)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestPlaybackHandler_GetWatchHistory_Pagination(t *testing.T) {
	h, _, progressRepo, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	for i := range 5 {
		progressRepo.Upsert(context.Background(), &playback.WatchProgress{
			ID: fmt.Sprintf("wp-%d", i), ProfileID: shared.ProfileID("profile-1"),
			MediaItemID: shared.MediaItemID(fmt.Sprintf("mi-%d", i)), Position: mustPlaybackDurationMs(t, int64(i*1000)),
			LastPlayedAt: time.Now(),
		})
	}

	resp, err := h.GetWatchHistory(ctx, &eveyv1.GetWatchHistoryRequest{
		Pagination: &eveyv1.PaginationRequest{Page: 1, PageSize: 2},
	})
	require.NoError(t, err)
	assert.Len(t, resp.Items, 2)
}

// GetNextUp is retired into GetResumeItems' rail: it answers empty even with
// completed episodes on record, so a client built before the merge shows no
// second row of the same episodes.
func TestPlaybackHandler_GetNextUp_RetiredAnswersEmpty(t *testing.T) {
	h, _, progressRepo, mediaQuery, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-1", ProfileID: "profile-1", MediaItemID: "mi-ep1",
		Position: mustPlaybackDurationMs(t, 30000), Completed: true, LastPlayedAt: time.Now(),
	})
	mediaQuery.Seed(&library.MediaItem{
		ID: "mi-ep1", Title: "Episode 1", Type: "episode",
	})

	resp, err := h.GetNextUp(ctx, &eveyv1.GetNextUpRequest{Limit: 10})

	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Empty(t, resp.Items)
}

func TestPlaybackHandler_GetNextUp_Unauthenticated(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	_, err := h.GetNextUp(context.Background(), &eveyv1.GetNextUpRequest{})
	require.Error(t, err)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestPlaybackHandler_GetSeriesPlayTarget(t *testing.T) {
	h, _, progressRepo, mediaQuery, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	mediaQuery.Seed(&library.MediaItem{ID: "show", Title: "Show", Type: "series"})
	mediaQuery.Seed(&library.MediaItem{ID: "s2e3", Title: "Episode 3", Type: "episode"})
	progressRepo.SeriesEpisodes = map[string][]playback.SeriesEpisode{"show": {
		{MediaItemID: "s1e1", Completed: true, LastPlayedAt: time.Unix(10, 0)},
		{MediaItemID: "s2e3", Position: mustPlaybackDurationMs(t, 42000), LastPlayedAt: time.Unix(20, 0)},
	}}

	resp, err := h.GetSeriesPlayTarget(ctx, &eveyv1.GetSeriesPlayTargetRequest{SeriesId: "show"})
	require.NoError(t, err)
	require.NotNil(t, resp.Item)
	assert.Equal(t, "s2e3", resp.Item.Id)
	assert.Equal(t, int64(42000), resp.PositionMs)
	assert.True(t, resp.Started)
}

func TestPlaybackHandler_GetSeriesPlayTarget_NoEpisodes(t *testing.T) {
	h, _, _, mediaQuery, _, _ := newTestPlaybackHandler()
	mediaQuery.Seed(&library.MediaItem{ID: "empty", Title: "Empty", Type: "series"})
	resp, err := h.GetSeriesPlayTarget(pbAdminCtx(), &eveyv1.GetSeriesPlayTargetRequest{SeriesId: "empty"})
	require.NoError(t, err)
	assert.Nil(t, resp.Item)
	assert.False(t, resp.Started)
}

func TestPlaybackHandler_GetSeriesPlayTarget_ParentalBlocksEpisode(t *testing.T) {
	h, _, progressRepo, mediaQuery, profileRepo, _ := newTestPlaybackHandler()
	ctx := context.Background()
	maxAge := 13
	profileRepo.Create(ctx, &user.Profile{ID: "profile-2", UserID: "user-2", Name: "Kid", IsKids: true,
		Parental: &user.ParentalSettings{MaxAge: &maxAge, Enabled: true}})
	mediaQuery.Seed(&library.MediaItem{ID: "show", Title: "Show", Type: "series"})
	mediaQuery.Seed(&library.MediaItem{ID: "ep-r", Title: "Adult episode", Type: "episode",
		Classification: &library.MediaClassification{OfficialRating: "R"}})
	progressRepo.SeriesEpisodes = map[string][]playback.SeriesEpisode{"show": {{MediaItemID: "ep-r"}}}

	resp, err := h.GetSeriesPlayTarget(userCtx("user-2", "profile-2"), &eveyv1.GetSeriesPlayTargetRequest{SeriesId: "show"})
	require.NoError(t, err)
	assert.Nil(t, resp.Item, "an episode the kids profile may not watch must not be handed out")
}

func TestPlaybackHandler_GetResumeItems_ParentalFiltersAdult(t *testing.T) {
	h, _, progressRepo, mediaQuery, profileRepo, _ := newTestPlaybackHandler()
	ctx := context.Background()

	maxAge := 13
	profileRepo.Create(ctx, &user.Profile{ID: "profile-2", UserID: "user-2", Name: "Kid", IsKids: true,
		Parental: &user.ParentalSettings{MaxAge: &maxAge, Enabled: true}})

	progressRepo.Upsert(ctx, &playback.WatchProgress{ID: "wp-r", ProfileID: "profile-2", MediaItemID: "mi-r",
		Position: mustPlaybackDurationMs(t, 30000), Completed: false, LastPlayedAt: time.Now()})
	progressRepo.Upsert(ctx, &playback.WatchProgress{ID: "wp-pg", ProfileID: "profile-2", MediaItemID: "mi-pg",
		Position: mustPlaybackDurationMs(t, 30000), Completed: false, LastPlayedAt: time.Now()})
	mediaQuery.Seed(&library.MediaItem{ID: "mi-r", Title: "Adult", Type: "movie",
		Classification: &library.MediaClassification{OfficialRating: "R"}})
	mediaQuery.Seed(&library.MediaItem{ID: "mi-pg", Title: "Family", Type: "movie",
		Classification: &library.MediaClassification{OfficialRating: "PG"}})

	resp, err := h.GetResumeItems(userCtx("user-2", "profile-2"), &eveyv1.GetResumeItemsRequest{Limit: 10})
	require.NoError(t, err)
	ids := make([]string, len(resp.Progress))
	for i, p := range resp.Progress {
		ids[i] = p.MediaItemId
	}
	assert.NotContains(t, ids, "mi-r", "adult resume entry must be hidden from a kids profile")
	assert.Contains(t, ids, "mi-pg", "kid-safe resume entry must remain")
}

func TestPlaybackHandler_MarkAsWatched_Unauthenticated(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	_, err := h.MarkAsWatched(context.Background(), &eveyv1.MarkAsWatchedRequest{MediaItemId: "mi-1"})
	require.Error(t, err)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestPlaybackHandler_MarkAsUnwatched_Unauthenticated(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	_, err := h.MarkAsUnwatched(context.Background(), &eveyv1.MarkAsUnwatchedRequest{MediaItemId: "mi-1"})
	require.Error(t, err)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestGetStreamInfo_DecisionFieldsPopulated(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-hevc",
		Title: "HEVC Movie",
		Type:  "movie",
		File:  &library.MediaFile{ContainerFormat: "matroska"},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-hevc", StreamType: "video", Codec: "hevc", Width: intPtr(3840), Height: intPtr(2160), Bitrate: int64Ptr(20000000), IsDefault: true},
		{MediaItemID: "mi-hevc", StreamType: "audio", Codec: "dts", Channels: intPtr(6), IsDefault: true},
	})

	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId: "mi-hevc",
	})

	require.NoError(t, err)
	assert.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_TRANSCODE, resp.PlayMethod)
	assert.Equal(t, "transcode", resp.VideoDecision)
	assert.Equal(t, "transcode", resp.AudioDecision)
	assert.Contains(t, resp.TranscodeReasons, "video_codec_unsupported")
	assert.Contains(t, resp.TranscodeReasons, "audio_codec_unsupported")
	assert.Contains(t, resp.TranscodeReasons, "container_incompatible")
}

// TestGetStreamInfo_ServedBitrate pins resp.Bitrate to the bitrate actually
// delivered: the source rate for direct play, the capped target for a
// transcode (far below a fat source) - the value the player and dashboard show.
func TestGetStreamInfo_ServedBitrate(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID: "mi-srv-dp", Title: "DP", Type: "movie",
		File: &library.MediaFile{ContainerFormat: "mp4", Bitrate: 5_000_000},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-srv-dp", StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-srv-dp", StreamType: "audio", Codec: "aac", Channels: new(2), IsDefault: true},
	})
	dp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-srv-dp", SupportedAudioCodecs: []string{"aac"}})
	require.NoError(t, err)
	require.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY, dp.PlayMethod)
	assert.Equal(t, int64(5_000_000), dp.Bitrate, "direct play serves the source bitrate")

	mediaQuery.Seed(&library.MediaItem{
		ID: "mi-srv-tc", Title: "TC", Type: "movie",
		File: &library.MediaFile{ContainerFormat: "matroska", Bitrate: 20_000_000},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-srv-tc", StreamType: "video", Codec: "hevc", Width: new(3840), Height: new(2160), Bitrate: int64Ptr(20000000), IsDefault: true},
		{MediaItemID: "mi-srv-tc", StreamType: "audio", Codec: "dts", Channels: new(6), IsDefault: true},
	})
	tc, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-srv-tc"})
	require.NoError(t, err)
	require.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_TRANSCODE, tc.PlayMethod)
	// The ladder follows the source bitrate (no cap set): the panel quotes the
	// source, not a placeholder.
	assert.Equal(t, int64(20_000_000), tc.Bitrate, "a transcode with no bitrate cap follows the source")
}

// TestPlaybackHandler_GetStreamInfo_CrossLibrary_NotFound verifies that a
// non-admin user requesting stream info for a media item whose library is NOT
// in their access list receives codes.NotFound (IDOR guard). Without this
// test the short-circuit "h.userAccess == nil → allow" in requireMediaAccess
// would mask any regression that made the check permissive.
func TestPlaybackHandler_GetStreamInfo_CrossLibrary_NotFound(t *testing.T) {
	h, mediaQueryRepo, _, libraryAccess := newTestPlaybackHandlerWithAccess()

	// Grant user-2 access to lib-1 only; lib-secret is not in the list.
	libraryAccess.Grant(context.Background(), "user-2", "lib-1")

	// Seed a media item that lives in lib-secret (the forbidden library).
	mediaQueryRepo.Seed(&library.MediaItem{
		ID:        "mi-secret",
		LibraryID: "lib-secret",
		Title:     "Secret Movie",
		Type:      "movie",
		File:      &library.MediaFile{ContainerFormat: "mp4"},
	})

	ctx := userCtx("user-2", "profile-2")
	_, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-secret"})

	require.Error(t, err)
	assert.Equal(t, codes.NotFound, status.Code(err), "cross-library access must be denied with NotFound")
}

// TestPlaybackHandler_GetStreamInfo_AllowedLibrary verifies the positive path:
// the same user CAN access a media item whose library IS in their grant list.
// This ensures the test above actually discriminates (a permissive check would
// make both pass, not just the denial test).
func TestPlaybackHandler_GetStreamInfo_AllowedLibrary(t *testing.T) {
	h, mediaQueryRepo, _, libraryAccess := newTestPlaybackHandlerWithAccess()

	// Grant user-2 access to lib-1.
	libraryAccess.Grant(context.Background(), "user-2", "lib-1")

	// Seed a media item in the allowed library.
	mediaQueryRepo.Seed(&library.MediaItem{
		ID:        "mi-allowed",
		LibraryID: "lib-1",
		Title:     "Allowed Movie",
		Type:      "movie",
		File:      &library.MediaFile{ContainerFormat: "mp4"},
	})

	ctx := userCtx("user-2", "profile-2")
	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-allowed"})

	require.NoError(t, err)
	assert.Equal(t, "mi-allowed", resp.MediaItemId)
}

// TestPlaybackHandler_StartStream_CrossLibrary_NotFound verifies that
// StartStream also enforces library access (it calls requireMediaAccess at
// l.181 of playback_handler.go).
func TestPlaybackHandler_StartStream_CrossLibrary_NotFound(t *testing.T) {
	h, mediaQueryRepo, _, libraryAccess := newTestPlaybackHandlerWithAccess()

	libraryAccess.Grant(context.Background(), "user-2", "lib-1")

	mediaQueryRepo.Seed(&library.MediaItem{
		ID:        "mi-secret2",
		LibraryID: "lib-secret",
		Title:     "Secret Movie 2",
		Type:      "movie",
	})

	ctx := userCtx("user-2", "profile-2")
	_, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-secret2",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
	})

	require.Error(t, err)
	assert.Equal(t, codes.NotFound, status.Code(err), "cross-library StartStream must be denied with NotFound")
}

// newTestPlaybackHandlerFull builds a playbackHandler with a wired userAccess
// service (so the library-access filter inside GetWatchHistory, GetResumeItems,
// and GetResumeItems is exercised) and also exposes the watch-progress repository so
// tests can seed progress rows. It registers user-1 (admin, profile-1) and
// user-2 (non-admin, profile-2) so a single handler covers both the filtered
// and the admin-bypass code paths.
func newTestPlaybackHandlerFull() (
	*playbackHandler,
	*pbfakes.FakeWatchProgressRepository,
	*libfakes.FakeMediaItemQueryRepo,
	*userfakes.FakeLibraryAccessRepository,
) {
	progressRepo := pbfakes.NewFakeWatchProgressRepository()
	sessionRepo := pbfakes.NewFakePlaySessionRepository()
	userRepo := userfakes.NewFakeUserRepository()
	profileRepo := userfakes.NewFakeProfileRepository()
	eventBus := sharedfakes.NewFakeEventBus()

	userRepo.Create(context.Background(), &user.User{ID: "user-1", Username: "admin", IsAdmin: true, Enabled: true})
	profileRepo.Create(context.Background(), &user.Profile{ID: "profile-1", UserID: "user-1", Name: "Admin"})
	userRepo.Create(context.Background(), &user.User{ID: "user-2", Username: "viewer", IsAdmin: false, Enabled: true})
	profileRepo.Create(context.Background(), &user.Profile{ID: "profile-2", UserID: "user-2", Name: "Default"})

	cmdSvc := appplayback.NewCommandService(progressRepo, sessionRepo, sessionRepo, userRepo, profileRepo, eventBus)
	querySvc := appplayback.NewQueryService(progressRepo, sessionRepo)

	mediaQueryRepo := libfakes.NewFakeMediaItemQueryRepo()
	streamRepo := libfakes.NewFakeMediaStreamRepository()
	searchIdx := libfakes.NewFakeSearchIndex()
	libQueryRepo := libfakes.NewFakeLibraryQueryRepo()
	libQuerySvc := applibrary.NewQueryService(libQueryRepo, mediaQueryRepo, streamRepo, searchIdx)

	apiKeyRepo := userfakes.NewFakeAPIKeyRepository()
	inviteRepo := userfakes.NewFakeInviteLinkRepository()
	qcRepo := userfakes.NewFakeQuickConnectRepository()
	libraryAccess := userfakes.NewFakeLibraryAccessRepository()
	userAccess := appuser.NewAccessService(
		userRepo, apiKeyRepo, inviteRepo, qcRepo,
		userfakes.NewFakePasswordHasher(), eventBus,
		appuser.WithLibraryAccess(libraryAccess),
	)
	userQuery := appuser.NewQueryService(userRepo, profileRepo, apiKeyRepo, inviteRepo, qcRepo)

	h := &playbackHandler{
		cmd:        cmdSvc,
		query:      querySvc,
		librarySvc: libQuerySvc,
		userQuery:  userQuery,
		userAccess: userAccess,
	}
	return h, progressRepo, mediaQueryRepo, libraryAccess
}

// TestPlaybackHandler_GetWatchHistory_LibraryAccessFilter proves that
// enrichWatchHistory drops items whose library is not in the caller's grant
// list. Without userAccess wired (as in newTestPlaybackHandler, which leaves it
// nil), getAllowedLibraryIDs always returns nil and the filter is never entered,
// so a regression leaking forbidden-library titles would pass green.
func TestPlaybackHandler_GetWatchHistory_LibraryAccessFilter(t *testing.T) {
	h, progressRepo, mediaQueryRepo, libraryAccess := newTestPlaybackHandlerFull()

	// Two items: one in the allowed library, one the caller is not granted.
	mediaQueryRepo.Seed(&library.MediaItem{ID: "mi-hist-ok", LibraryID: "lib-allowed", Type: "movie", Title: "Allowed"})
	mediaQueryRepo.Seed(&library.MediaItem{ID: "mi-hist-no", LibraryID: "lib-forbidden", Type: "movie", Title: "Forbidden"})

	// user-2 may only access lib-allowed.
	libraryAccess.Grant(context.Background(), "user-2", "lib-allowed")

	// Seed watch history for the restricted user (profile-2).
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-hist-ok", ProfileID: "profile-2", MediaItemID: "mi-hist-ok",
		Position: mustPlaybackDurationMs(t, 10000), LastPlayedAt: time.Now(),
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-hist-no", ProfileID: "profile-2", MediaItemID: "mi-hist-no",
		Position: mustPlaybackDurationMs(t, 10000), LastPlayedAt: time.Now(),
	})

	// Seed watch history for the admin (profile-1) so the bypass sub-test can
	// assert that both items are visible without a filter.
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-hist-adm-ok", ProfileID: "profile-1", MediaItemID: "mi-hist-ok",
		Position: mustPlaybackDurationMs(t, 10000), LastPlayedAt: time.Now(),
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-hist-adm-no", ProfileID: "profile-1", MediaItemID: "mi-hist-no",
		Position: mustPlaybackDurationMs(t, 10000), LastPlayedAt: time.Now(),
	})

	t.Run("restricted user sees only allowed-library items", func(t *testing.T) {
		resp, err := h.GetWatchHistory(pbUserCtx("user-2", "profile-2"), &eveyv1.GetWatchHistoryRequest{Limit: 10})
		require.NoError(t, err)
		ids := make([]string, len(resp.Items))
		for i, it := range resp.Items {
			ids[i] = it.MediaItemId
		}
		assert.Contains(t, ids, "mi-hist-ok", "allowed-library item must appear in history")
		assert.NotContains(t, ids, "mi-hist-no", "forbidden-library item must be filtered out of history")
	})

	t.Run("admin ctx bypasses library filter and sees both", func(t *testing.T) {
		resp, err := h.GetWatchHistory(pbAdminCtx(), &eveyv1.GetWatchHistoryRequest{Limit: 10})
		require.NoError(t, err)
		ids := make([]string, len(resp.Items))
		for i, it := range resp.Items {
			ids[i] = it.MediaItemId
		}
		assert.Contains(t, ids, "mi-hist-ok", "admin must see the allowed-library item")
		assert.Contains(t, ids, "mi-hist-no", "admin must see the forbidden-library item (no filter for admins)")
	})
}

// TestPlaybackHandler_GetResumeItems_LibraryAccessFilter proves that the
// resume-items library-access gate drops entries from libraries the caller
// cannot access. The filter branch is only reached when allowedIDs is non-nil,
// which requires userAccess to be wired on the handler.
func TestPlaybackHandler_GetResumeItems_LibraryAccessFilter(t *testing.T) {
	h, progressRepo, mediaQueryRepo, libraryAccess := newTestPlaybackHandlerFull()

	mediaQueryRepo.Seed(&library.MediaItem{ID: "mi-res-ok", LibraryID: "lib-allowed", Type: "movie", Title: "Allowed"})
	mediaQueryRepo.Seed(&library.MediaItem{ID: "mi-res-no", LibraryID: "lib-forbidden", Type: "movie", Title: "Forbidden"})

	libraryAccess.Grant(context.Background(), "user-2", "lib-allowed")

	// GetResumeItems requires incomplete progress with a non-zero position.
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-res-ok", ProfileID: "profile-2", MediaItemID: "mi-res-ok",
		Position: mustPlaybackDurationMs(t, 30000), Completed: false, LastPlayedAt: time.Now(),
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-res-no", ProfileID: "profile-2", MediaItemID: "mi-res-no",
		Position: mustPlaybackDurationMs(t, 30000), Completed: false, LastPlayedAt: time.Now(),
	})

	// Admin profile-1 resume items for the bypass sub-test.
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-res-adm-ok", ProfileID: "profile-1", MediaItemID: "mi-res-ok",
		Position: mustPlaybackDurationMs(t, 30000), Completed: false, LastPlayedAt: time.Now(),
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-res-adm-no", ProfileID: "profile-1", MediaItemID: "mi-res-no",
		Position: mustPlaybackDurationMs(t, 30000), Completed: false, LastPlayedAt: time.Now(),
	})

	t.Run("restricted user sees only allowed-library items", func(t *testing.T) {
		resp, err := h.GetResumeItems(pbUserCtx("user-2", "profile-2"), &eveyv1.GetResumeItemsRequest{Limit: 10})
		require.NoError(t, err)
		ids := make([]string, len(resp.Progress))
		for i, p := range resp.Progress {
			ids[i] = p.MediaItemId
		}
		assert.Contains(t, ids, "mi-res-ok", "allowed-library resume item must appear")
		assert.NotContains(t, ids, "mi-res-no", "forbidden-library resume item must be filtered out")
	})

	t.Run("admin ctx bypasses library filter and sees both", func(t *testing.T) {
		resp, err := h.GetResumeItems(pbAdminCtx(), &eveyv1.GetResumeItemsRequest{Limit: 10})
		require.NoError(t, err)
		ids := make([]string, len(resp.Progress))
		for i, p := range resp.Progress {
			ids[i] = p.MediaItemId
		}
		assert.Contains(t, ids, "mi-res-ok", "admin must see the allowed-library resume item")
		assert.Contains(t, ids, "mi-res-no", "admin must see the forbidden-library resume item (no filter for admins)")
	})
}

func TestServedAudioBitrateBps(t *testing.T) {
	i64 := func(v int64) *int64 { return &v }
	i := func(v int) *int { return &v }

	tests := []struct {
		name        string
		decision    transcoding.PlaybackDecision
		srcChannels *int
		srcBitrate  *int64
		want        int64
	}{
		{
			name:        "hybrid rung (video copied), 5.1: the rendition base scaled to 6 channels",
			decision:    transcoding.PlaybackDecision{AudioDecision: "transcode", VideoDecision: "copy", MaxAudioChannels: 6},
			srcChannels: i(6),
			want:        384_000, // 6 x 64k, the per-channel rule - not the stereo base
		},
		{
			// Derived from the constant: the panel must quote whatever the encoder
			// is handed, and that base moved once already (128 -> 192,
			// see domain/transcoding/audio_bitrate.go). A literal here would let the
			// panel drift from the argv, which is the one thing this test exists for.
			name:        "hybrid rung, stereo: the rendition base, unscaled",
			decision:    transcoding.PlaybackDecision{AudioDecision: "transcode", VideoDecision: "copy", MaxAudioChannels: 6},
			srcChannels: i(2),
			want:        transcoding.AudioRenditionBaseKbps * 1000,
		},
		{
			name:        "full transcode, stereo: the ladder rung's own base",
			decision:    transcoding.PlaybackDecision{AudioDecision: "transcode", VideoDecision: "transcode", AudioBitrate: 192, MaxAudioChannels: 6},
			srcChannels: i(2),
			want:        192_000,
		},
		{
			name:        "7.1 source is served as 5.1: scaled to the CAP, not the source",
			decision:    transcoding.PlaybackDecision{AudioDecision: "transcode", VideoDecision: "copy", MaxAudioChannels: 6},
			srcChannels: i(8),
			want:        384_000,
		},
		{
			name:       "audio copied: the source's own rate",
			decision:   transcoding.PlaybackDecision{AudioDecision: "copy", VideoDecision: "copy"},
			srcBitrate: i64(640_000),
			want:       640_000,
		},
		{
			name:     "audio copied, source declares nothing: unknown, row hides",
			decision: transcoding.PlaybackDecision{AudioDecision: "copy", VideoDecision: "copy"},
			want:     0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			streams := []*library.MediaStream{{
				StreamType: library.Audio,
				Channels:   tc.srcChannels,
				Bitrate:    tc.srcBitrate,
			}}
			d := tc.decision
			assert.Equal(t, tc.want, servedAudioBitrateBps(&d, streams, 0))
		})
	}
}

// The panel quotes the track the viewer picked, not the file's first one: a
// 5.1 first track and a stereo commentary chosen must read as stereo.
func TestServedAudioBitrate_UsesTheChosenTrack(t *testing.T) {
	six, two := 6, 2
	first, second := int64(640_000), int64(128_000)
	streams := []*library.MediaStream{
		{StreamType: library.Audio, Channels: &six, Bitrate: &first},
		{StreamType: library.Audio, Channels: &two, Bitrate: &second},
	}
	copied := transcoding.PlaybackDecision{AudioDecision: "copy", VideoDecision: "copy"}
	assert.Equal(t, second, servedAudioBitrateBps(&copied, streams, 1))
	assert.Equal(t, first, servedAudioBitrateBps(&copied, streams, 0))
	assert.Equal(t, first, servedAudioBitrateBps(&copied, streams, 7), "an ordinal past the last track falls back to the first")

	transcoded := transcoding.PlaybackDecision{AudioDecision: "transcode", VideoDecision: "transcode", AudioBitrate: 128}
	assert.Equal(t, 2, servedAudioChannels(&transcoded, streams, 1))
	assert.Equal(t, 6, servedAudioChannels(&transcoded, streams, 0))
}

// During a cast the TV consumes admin commands itself (its alive beacon polls
// them); the phone's 3s progress tick must NOT win that race - it used to eat
// "pause" and apply it to its own muted local player, so the admin's button
// visibly did nothing on the TV.
func TestPlaybackHandler_ReportProgress_CastSessionDoesNotConsumeCommand(t *testing.T) {
	h, _, _, _, _, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	startResp, err := h.StartStream(ctx, &eveyv1.StartStreamRequest{
		MediaItemId: "mi-1",
		PlayMethod:  eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY,
		DeviceName:  "Phone",
	})
	require.NoError(t, err)
	require.NoError(t, h.cmd.SetRemoteCommand(ctx, startResp.Id, "pause"))

	// Phone tick WHILE CASTING (castDeviceName set): command left in place.
	resp, err := h.ReportProgress(ctx, &eveyv1.ReportProgressRequest{
		SessionId: startResp.Id, PositionMs: 1000, CastDeviceName: "Salon TV",
	})
	require.NoError(t, err)
	assert.Empty(t, resp.RemoteCommand, "a casting phone must not consume the TV's command")

	// The TV's poll gets it.
	cmd, err := h.cmd.ConsumeCastCommand(ctx, "profile-1", "mi-1")
	require.NoError(t, err)
	assert.Equal(t, "pause", cmd)

	// Local playback (no castDeviceName): the phone consumes as always.
	require.NoError(t, h.cmd.SetRemoteCommand(ctx, startResp.Id, "play"))
	resp, err = h.ReportProgress(ctx, &eveyv1.ReportProgressRequest{
		SessionId: startResp.Id, PositionMs: 2000,
	})
	require.NoError(t, err)
	assert.Equal(t, "play", resp.RemoteCommand)
}

// getAllowedLibraryIDs returns nil on error, and nil reads as "unrestricted"
// everywhere downstream - the function says so itself two lines above, where an
// unwired port deliberately returns an EMPTY slice instead so a wiring
// regression denies. The three call sites discarded the error
// (`allowedIDs, _ :=`), so a database outage took the nil branch and widened
// visibility instead of narrowing it. That is a fail-OPEN in a codebase whose
// stated posture everywhere else is fail-closed.
func TestPlaybackHandler_LibraryAccessLookupFailure_DeniesRatherThanOpens(t *testing.T) {
	h, progressRepo, mediaQueryRepo, libraryAccess := newTestPlaybackHandlerFull()

	mediaQueryRepo.Seed(&library.MediaItem{ID: "mi-fail-ok", LibraryID: "lib-allowed", Type: "movie", Title: "Allowed"})
	mediaQueryRepo.Seed(&library.MediaItem{ID: "mi-fail-no", LibraryID: "lib-forbidden", Type: "movie", Title: "Forbidden"})

	require.NoError(t, libraryAccess.Grant(context.Background(), "user-2", "lib-allowed"))

	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-fail-ok", ProfileID: "profile-2", MediaItemID: "mi-fail-ok",
		Position: mustPlaybackDurationMs(t, 10000), LastPlayedAt: time.Now(),
	})
	progressRepo.Upsert(context.Background(), &playback.WatchProgress{
		ID: "wp-fail-no", ProfileID: "profile-2", MediaItemID: "mi-fail-no",
		Position: mustPlaybackDurationMs(t, 10000), LastPlayedAt: time.Now(),
	})

	// The grant store goes down AFTER the grants exist.
	libraryAccess.Err = errors.New("library_access unavailable")

	resp, err := h.GetWatchHistory(pbUserCtx("user-2", "profile-2"), &eveyv1.GetWatchHistoryRequest{Limit: 10})
	require.NoError(t, err)
	ids := make([]string, len(resp.Items))
	for i, it := range resp.Items {
		ids[i] = it.MediaItemId
	}
	assert.NotContains(t, ids, "mi-fail-no",
		"the grant lookup failed, so the caller's allowed set is UNKNOWN - showing a "+
			"forbidden-library item means a database outage widened what the user can see")
}

// The stream list is the whole input of the playback decision: it starts at
// direct_play/copy/copy and only the rules that ITERATE over the streams can
// demote it. Logging the read error and carrying on with a nil list therefore
// does not degrade the answer, it invents one - the server hands back a play
// method (direct play, or direct stream when only the container rule fires)
// without ever having looked at what is inside the file, and the client acts
// on it. An item with no streams recorded is NOT this case: that read
// succeeds, and answering optimistically for it stays deliberate.
func TestPlaybackHandler_GetStreamInfo_StreamReadErrorIsNotDirectPlay(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-1",
		Title: "Some Movie",
		Type:  "movie",
		File:  &library.MediaFile{ContainerFormat: "mkv"},
	})
	streamRepo.Err = errors.New("db down")

	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-1"})
	if err == nil {
		t.Fatalf("want an error when the streams cannot be read, got PlayMethod=%v", resp.PlayMethod)
	}
	if status.Code(err) != codes.Internal {
		t.Fatalf("want Internal, got %v", err)
	}
}

// The mark-watched pair shares one error contract: another profile's id is
// refused up front, a profile that vanished (deleted while the client still
// held its token) answers NotFound, and a storage failure is a sanitized
// Internal rather than a leaked message or a 404 the client would stop
// retrying on.
func TestPlaybackHandler_MarkWatched_ErrorMapping(t *testing.T) {
	h, _, progressRepo, _, profileRepo, _ := newTestPlaybackHandler()
	ctx := pbAdminCtx()

	_, err := h.MarkAsWatched(ctx, &eveyv1.MarkAsWatchedRequest{MediaItemId: "mi-1", ProfileId: "profile-other"})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = h.MarkAsUnwatched(ctx, &eveyv1.MarkAsUnwatchedRequest{MediaItemId: "mi-1", ProfileId: "profile-other"})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))

	progressRepo.Err = errors.New("disk full at /var/lib/evey")
	_, err = h.MarkAsWatched(ctx, &eveyv1.MarkAsWatchedRequest{MediaItemId: "mi-1"})
	assert.Equal(t, codes.Internal, status.Code(err))
	assert.NotContains(t, err.Error(), "/var/lib")
	_, err = h.MarkAsUnwatched(ctx, &eveyv1.MarkAsUnwatchedRequest{MediaItemId: "mi-1"})
	assert.Equal(t, codes.Internal, status.Code(err))
	assert.NotContains(t, err.Error(), "/var/lib")
	progressRepo.Err = nil

	require.NoError(t, profileRepo.Delete(context.Background(), "profile-1"))
	_, err = h.MarkAsWatched(ctx, &eveyv1.MarkAsWatchedRequest{MediaItemId: "mi-1"})
	assert.Equal(t, codes.NotFound, status.Code(err))
	_, err = h.MarkAsUnwatched(ctx, &eveyv1.MarkAsUnwatchedRequest{MediaItemId: "mi-1"})
	assert.Equal(t, codes.NotFound, status.Code(err))

	// A transient profile lookup failure is NOT a 404: the client must retry.
	profileRepo.Err = errors.New("db down")
	_, err = h.MarkAsWatched(ctx, &eveyv1.MarkAsWatchedRequest{MediaItemId: "mi-1"})
	assert.Equal(t, codes.Internal, status.Code(err))
}

// A file stored in one-track blocks is never handed out as a raw direct-play
// URL: routed to the HLS master, where the VOD gate answers the typed 503
// (file_needs_remux) every client renders instead of a stall.
func TestGetStreamInfo_ChunkedFile_RoutesToHLSForTheRefusal(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	h.decider = copyRungDecider()
	ctx := pbAdminCtx()

	mediaQuery.Seed(&library.MediaItem{
		ID:    "mi-chunked",
		Title: "Blocks Movie",
		Type:  "movie",
		File:  &library.MediaFile{ContainerFormat: "mp4", InterleaveBackstepMs: 366_000},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-chunked", StreamType: "video", Codec: "h264", Profile: "High", Level: new(40), Keyframes: copyRungKeyframes, Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-chunked", StreamType: "audio", Codec: "aac", Channels: new(2), IsDefault: true},
	})

	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-chunked", SupportedAudioCodecs: []string{"aac"}})

	require.NoError(t, err)
	assert.Equal(t, eveyv1.PlayMethod_PLAY_METHOD_TRANSCODE, resp.PlayMethod)
	assert.Contains(t, resp.TranscodeUrl, "hls/master.m3u8")
	assert.Empty(t, resp.DirectPlayUrl)
	// The DECISION carries the reason (the handler no longer rejudges the
	// file): the client can name why, and both tracks keep their copy verdicts.
	assert.Contains(t, resp.TranscodeReasons, "file_needs_remux")
	assert.Equal(t, "copy", resp.VideoDecision)
	assert.Equal(t, "copy", resp.AudioDecision)
}

// copyRungKeyframes is the keyframe index a probed source carries once
// backfilled: without one the copy rung stays closed and the plan re-encodes.
var copyRungKeyframes = []int64{0, 2000, 4000}

// copyRungDecider is a plan resolver with a copy rung wired. Stream info
// reports the plan's verdict: with no copy producer the video is re-encoded
// whatever the codecs say, so a test about the copy path needs the rung.
func copyRungDecider() apptranscoding.PlaybackDecider {
	return &apptranscoding.PlanResolver{CopyProducer: copyRungProducer{}}
}

type copyRungProducer struct{}

func (copyRungProducer) Profiles(base []transcoding.HLSProfile, _ apptranscoding.SourceDims, _ transcoding.PlaybackDecision, _ transcoding.EncodeCapability) []transcoding.HLSProfile {
	return base
}

func (copyRungProducer) EnsureSegmentRange(context.Context, apptranscoding.DecisionFingerprint, int, int) error {
	panic("copyRungProducer: stream info never produces segments")
}

func (copyRungProducer) PreWarm(apptranscoding.DecisionFingerprint, int, int) {
	panic("copyRungProducer: stream info never pre-warms")
}

func (copyRungProducer) WaitBudget() time.Duration { return 0 }

func (copyRungProducer) NotifyClientHint(string, int, int, bool, int) {}
func (copyRungProducer) ActiveSessionCount() int                      { return 0 }
func (copyRungProducer) RemoveSession(string)                         {}
func (copyRungProducer) Close()                                       {}

// A copied video with a transcoded audio track (H.264 + DTS to an AAC client):
// the total used to quote the whole source - DTS included - although the DTS
// never leaves the server. The served total swaps the source audio for the
// audio actually served.
func TestGetStreamInfo_ServedBitrate_CopiedVideoSwapsTheAudio(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	mediaQuery.Seed(&library.MediaItem{
		ID: "mi-srv-vc", Title: "VC", Type: "movie",
		File: &library.MediaFile{ContainerFormat: "matroska", Bitrate: 8_000_000},
	})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-srv-vc", StreamType: "video", Codec: "h264", Profile: "High", Level: new(40), Width: new(1920), Height: new(1080), Bitrate: int64Ptr(6_400_000), IsDefault: true},
		{MediaItemID: "mi-srv-vc", StreamType: "audio", Codec: "dts", Channels: new(6), Bitrate: int64Ptr(1_536_000), IsDefault: true},
	})
	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId: "mi-srv-vc", SupportedCodecs: []string{"h264"}, SupportedAudioCodecs: []string{"aac"},
	})
	require.NoError(t, err)
	require.NotEqual(t, eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY, resp.PlayMethod)
	require.Positive(t, resp.AudioBitrate, "the served audio rate is known")
	assert.Equal(t, int64(8_000_000-1_536_000)+resp.AudioBitrate, resp.Bitrate,
		"total = source - the DTS that stays home + the audio actually served")
}

// Every playback decision is logged with what the client declared: a decoder
// error reported later is then read against the capabilities the device
// claimed and the verdict they produced, instead of being guessed at.
func TestGetStreamInfo_LogsTheCapabilitiesAndTheDecision(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	mediaQuery.Seed(&library.MediaItem{ID: "mi-log", Title: "Film", Type: "movie", File: &library.MediaFile{ContainerFormat: "mp4"}})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-log", StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), Bitrate: new(int64(5000000)), IsDefault: true},
		{MediaItemID: "mi-log", StreamType: "audio", Codec: "aac", Channels: new(2), IsDefault: true},
	})
	_, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
		MediaItemId: "mi-log", SupportedCodecs: []string{"h264", "hevc"}, SupportedAudioCodecs: []string{"aac"},
		MaxH264Level: 51, MaxWidth: 3840, MaxHeight: 2160, SupportsHdr: true, MaxAudioChannels: 6,
		SupportedPixelFormats: []string{"yuv420p"},
	})
	require.NoError(t, err)

	var line map[string]any
	for raw := range bytes.SplitSeq(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		var l map[string]any
		if json.Unmarshal(raw, &l) == nil && l["msg"] == "playback decision" {
			line = l
		}
	}
	require.NotNil(t, line, "no playback decision line in %s", buf.String())
	for k, want := range map[string]any{
		"media_id": "mi-log", "play_method": "direct_play", "video_decision": "copy", "audio_decision": "copy",
		"max_h264_level": float64(51), "max_width": float64(3840), "max_height": float64(2160), "hdr": true,
		"max_audio_channels": float64(6), "video_codecs": "h264,hevc", "audio_codecs": "aac", "pixel_formats": "yuv420p",
	} {
		assert.Equal(t, want, line[k], "field %s", k)
	}
	assert.Contains(t, line, "reasons")
}

// A title whose file is gone from disk (deleted by hand, before the library
// rescan prunes it) is refused at negotiation with a reason the apps read,
// instead of a direct play the player only learns about as a 404, and the
// library is rescanned so the title leaves every list.
func TestGetStreamInfo_FileGoneFromDisk(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	present := filepath.Join(t.TempDir(), "here.mkv")
	require.NoError(t, os.WriteFile(present, []byte("x"), 0o644))
	mediaQuery.Seed(&library.MediaItem{ID: "mi-gone", LibraryID: "lib-1", Title: "Gone", Type: "episode", File: &library.MediaFile{Path: filepath.Join(t.TempDir(), "deleted.mkv"), ContainerFormat: "mkv"}})
	mediaQuery.Seed(&library.MediaItem{ID: "mi-here", LibraryID: "lib-1", Title: "Here", Type: "movie", File: &library.MediaFile{Path: present, ContainerFormat: "mkv"}})
	for _, id := range []string{"mi-gone", "mi-here"} {
		streamRepo.CreateBatch(context.Background(), []*library.MediaStream{{MediaItemID: shared.MediaItemID(id), StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), IsDefault: true}})
	}
	rescanned := make(chan string, 2)
	h.rescanLibrary = func(_ context.Context, libraryID string) { rescanned <- libraryID }

	_, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-gone"})
	st, _ := status.FromError(err)
	require.Equal(t, codes.NotFound, st.Code(), "%v", err)
	var reason string
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			reason = info.Reason
		}
	}
	assert.Equal(t, MediaFileMissingReason, reason)
	select {
	case lib := <-rescanned:
		assert.Equal(t, "lib-1", lib)
	case <-time.After(2 * time.Second):
		t.Fatal("the library holding the missing file must be rescanned")
	}

	_, err = h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-here"})
	require.NoError(t, err)
	assert.Empty(t, rescanned, "a title whose file is there triggers nothing")
}

// Without a selected index the HLS master serves the track the profile's
// languages pick, not the container default: the stream-info verdict must
// judge that same track (the French DTS here, re-encoded for an AAC client).
func TestGetStreamInfo_JudgesTheLanguagePreferredTrack(t *testing.T) {
	h, _, _, mediaQuery, profileRepo, streamRepo := newTestPlaybackHandler()
	require.NoError(t, profileRepo.Create(context.Background(), &user.Profile{
		ID: "profile-fr", UserID: "user-1", Name: "French", AudioLanguages: []string{"fr"},
	}))
	mediaQuery.Seed(&library.MediaItem{ID: "mi-lang-audio", Title: "Dual Audio", Type: "movie", File: &library.MediaFile{ContainerFormat: "mp4"}})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-lang-audio", StreamIndex: 0, StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-lang-audio", StreamIndex: 1, StreamType: "audio", Codec: "aac", Language: "eng", Channels: new(2), IsDefault: true},
		{MediaItemID: "mi-lang-audio", StreamIndex: 2, StreamType: "audio", Codec: "dts", Language: "fre", Channels: new(6)},
	})
	req := &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-lang-audio", SupportedAudioCodecs: []string{"aac", "mp3"}}

	resp, err := h.GetStreamInfo(ctxWithClaims("user-1", "profile-fr", true), req)
	require.NoError(t, err)
	assert.Equal(t, "transcode", resp.AudioDecision, "the French DTS the master serves is re-encoded")

	resp, err = h.GetStreamInfo(ctxWithClaims("user-1", "profile-1", true), req)
	require.NoError(t, err)
	assert.Equal(t, "copy", resp.AudioDecision, "no language preference: the default English AAC")
}

// The audio language the settings pages write (a preference write) is the
// one the verdict and the master pick the track by: before, it landed in the
// preference map, playback read the empty column and served the file's
// default English track to a profile set to French.
func TestGetStreamInfo_PicksTheTrackOfTheLanguageTheSettingsWrote(t *testing.T) {
	h, _, _, mediaQuery, profileRepo, streamRepo := newTestPlaybackHandler()
	ctx := context.Background()
	mediaQuery.Seed(&library.MediaItem{ID: "mi-two-langs", Title: "Two Languages", Type: "movie", File: &library.MediaFile{ContainerFormat: "matroska"}})
	streamRepo.CreateBatch(ctx, []*library.MediaStream{
		{MediaItemID: "mi-two-langs", StreamIndex: 0, StreamType: "video", Codec: "h264", Width: new(1280), Height: new(720), Bitrate: int64Ptr(2000000), IsDefault: true},
		{MediaItemID: "mi-two-langs", StreamIndex: 1, StreamType: "audio", Codec: "aac", Language: "eng", Channels: new(2), IsDefault: true},
		{MediaItemID: "mi-two-langs", StreamIndex: 2, StreamType: "audio", Codec: "aac", Language: "fre", Channels: new(2)},
	})
	req := &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-two-langs", SupportedAudioCodecs: []string{"aac"}}
	viewer := ctxWithClaims("user-1", "profile-1", true)

	resp, err := h.GetStreamInfo(viewer, req)
	require.NoError(t, err)
	require.NotNil(t, resp.AudioStreamIndex)
	assert.Equal(t, int32(1), *resp.AudioStreamIndex, "no language set: the file's default track")

	for _, tc := range []struct {
		write string
		want  int32
	}{
		{"fr", 2},
		{"en", 1},
		{"de,fr", 2},
		{"", 1},
	} {
		p, err := profileRepo.GetByID(ctx, "profile-1")
		require.NoError(t, err)
		require.NoError(t, mergeProfilePreferences(p, map[string]string{user.PrefKeyAudioLanguages: tc.write}))
		require.NoError(t, profileRepo.Update(ctx, p))

		resp, err = h.GetStreamInfo(viewer, req)
		require.NoError(t, err)
		require.NotNil(t, resp.AudioStreamIndex)
		assert.Equal(t, tc.want, *resp.AudioStreamIndex, "audio language %q", tc.write)
	}
}

// A commentary track flagged default is not the implicit pick (the master
// skips it): the verdict judges the main track the master serves.
func TestGetStreamInfo_SkipsACommentaryDefaultTrack(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	mediaQuery.Seed(&library.MediaItem{ID: "mi-commentary", Title: "Commentary Default", Type: "movie", File: &library.MediaFile{ContainerFormat: "mp4"}})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-commentary", StreamIndex: 0, StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-commentary", StreamIndex: 1, StreamType: "audio", Codec: "aac", Language: "eng", Channels: new(2), IsDefault: true, Commentary: true},
		{MediaItemID: "mi-commentary", StreamIndex: 2, StreamType: "audio", Codec: "dts", Language: "eng", Channels: new(6)},
	})
	resp, err := h.GetStreamInfo(pbAdminCtx(), &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-commentary", SupportedAudioCodecs: []string{"aac", "mp3"}})
	require.NoError(t, err)
	assert.Equal(t, "transcode", resp.AudioDecision, "the DTS main track the master serves is re-encoded, not the AAC commentary")
}

// A file that stores its audio before the picture: the track a viewer picks
// is stream 0, which the older field cannot name (proto3 reads 0 as unset).
func TestGetStreamInfo_SelectingAudioStreamZero(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	mediaQuery.Seed(&library.MediaItem{ID: "mi-a0", Title: "Audio First", Type: "movie", File: &library.MediaFile{ContainerFormat: "mp4"}})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-a0", StreamIndex: 0, StreamType: "audio", Codec: "dts", Channels: new(6), SampleRate: new(48000)},
		{MediaItemID: "mi-a0", StreamIndex: 1, StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-a0", StreamIndex: 2, StreamType: "audio", Codec: "aac", Channels: new(2), SampleRate: new(48000), IsDefault: true},
	})
	zero := int32(0)

	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-a0", SupportedAudioCodecs: []string{"aac"}, SelectedAudioStreamIndex: &zero})
	require.NoError(t, err)
	assert.Equal(t, "transcode", resp.AudioDecision, "the DTS at stream 0 is the one judged")
	require.NotNil(t, resp.AudioStreamIndex)
	assert.Equal(t, int32(0), *resp.AudioStreamIndex)

	// The older field's 0 still means "no selection": the default AAC.
	resp, err = h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-a0", SupportedAudioCodecs: []string{"aac"}})
	require.NoError(t, err)
	require.NotNil(t, resp.AudioStreamIndex)
	assert.Equal(t, int32(2), *resp.AudioStreamIndex)
}

// The verdict names the track it judged, so a player playing the file itself
// puts that track on: the file's default here, the selection there.
func TestGetStreamInfo_ReportsTheJudgedAudioTrack(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	mediaQuery.Seed(&library.MediaItem{ID: "mi-judged", Title: "Two Languages", Type: "movie", File: &library.MediaFile{ContainerFormat: "matroska"}})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-judged", StreamIndex: 0, StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-judged", StreamIndex: 1, StreamType: "audio", Codec: "eac3", Language: "ger", Channels: new(6), SampleRate: new(48000)},
		{MediaItemID: "mi-judged", StreamIndex: 4, StreamType: "audio", Codec: "ac3", Language: "fre", Channels: new(6), SampleRate: new(48000), IsDefault: true},
	})
	codecs := []string{"aac", "ac3", "eac3"}

	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-judged", SupportedAudioCodecs: codecs})
	require.NoError(t, err)
	require.NotNil(t, resp.AudioStreamIndex)
	assert.Equal(t, int32(4), *resp.AudioStreamIndex)

	resp, err = h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-judged", SupportedAudioCodecs: codecs, AudioStreamIndex: 1})
	require.NoError(t, err)
	require.NotNil(t, resp.AudioStreamIndex)
	assert.Equal(t, int32(1), *resp.AudioStreamIndex)
}

// With no server language wired, the verdict picks the track the HLS master
// serves: that default is English, ahead of the file's default flag.
func TestGetStreamInfo_UnwiredServerLanguageMatchesTheMaster(t *testing.T) {
	h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
	ctx := pbAdminCtx()
	mediaQuery.Seed(&library.MediaItem{ID: "mi-lang", Title: "Two Languages", Type: "movie", File: &library.MediaFile{ContainerFormat: "matroska"}})
	streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
		{MediaItemID: "mi-lang", StreamIndex: 0, StreamType: "video", Codec: "h264", Width: new(1920), Height: new(1080), Bitrate: int64Ptr(5000000), IsDefault: true},
		{MediaItemID: "mi-lang", StreamIndex: 1, StreamType: "audio", Codec: "dts", Language: "eng", Channels: new(6), SampleRate: new(48000)},
		{MediaItemID: "mi-lang", StreamIndex: 2, StreamType: "audio", Codec: "ac3", Language: "fre", Channels: new(6), SampleRate: new(48000), IsDefault: true},
	})
	resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{MediaItemId: "mi-lang", SupportedAudioCodecs: []string{"aac", "ac3"}})
	require.NoError(t, err)
	require.NotNil(t, resp.AudioStreamIndex)
	assert.Equal(t, int32(1), *resp.AudioStreamIndex)
	assert.Equal(t, "transcode", resp.AudioDecision, "the master serves the English DTS, re-encoded")
}

// A native player names a file's tracks by the file's own numbers: the
// stream info carries them so the player can be put on the judged one.
func TestMediaStreamToProto_CarriesTheFileTrackNumber(t *testing.T) {
	n := 5
	pb := mediaStreamToProto(&library.MediaStream{StreamIndex: 4, StreamType: "audio", Codec: "ac3", SourceTrackID: &n}, false)
	require.NotNil(t, pb.SourceTrackId)
	assert.Equal(t, int32(5), *pb.SourceTrackId)
	assert.Nil(t, mediaStreamToProto(&library.MediaStream{StreamIndex: 1, StreamType: "audio"}, false).SourceTrackId)
}

// A container a device's demuxer stops on is never handed out as a raw
// direct-play URL, even to a television that demuxes Matroska: the tracks
// copy through the HLS master instead. Whether the scan measured the damage
// or a device reported its refusal, the answer is the same.
func TestGetStreamInfo_DamagedContainer_RemuxesForANativePlayer(t *testing.T) {
	for name, file := range map[string]*library.MediaFile{
		"measured damage":     {ContainerFormat: "matroska", ContainerDamagedBytes: 6},
		"a device refused it": {ContainerFormat: "matroska", DirectPlayRefused: true},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _, mediaQuery, _, streamRepo := newTestPlaybackHandler()
			h.decider = copyRungDecider()
			ctx := pbAdminCtx()
			mediaQuery.Seed(&library.MediaItem{ID: "mi-damaged", Title: "Damaged", Type: "movie", File: file})
			streamRepo.CreateBatch(context.Background(), []*library.MediaStream{
				{MediaItemID: "mi-damaged", StreamType: "video", Codec: "h264", Profile: "High", Level: new(40), Keyframes: copyRungKeyframes, Width: new(1920), Height: new(824), Bitrate: int64Ptr(3000000), IsDefault: true},
				{MediaItemID: "mi-damaged", StreamType: "audio", Codec: "ac3", Channels: new(2), IsDefault: true},
			})

			resp, err := h.GetStreamInfo(ctx, &eveyv1.GetStreamInfoRequest{
				MediaItemId:          "mi-damaged",
				SupportedCodecs:      []string{"h264", "hevc", "vp9"},
				SupportedAudioCodecs: []string{"aac", "ac3"},
				SupportedContainers:  []string{"mp4", "mkv", "webm", "hls"},
			})

			require.NoError(t, err)
			assert.NotEqual(t, eveyv1.PlayMethod_PLAY_METHOD_DIRECT_PLAY, resp.PlayMethod)
			assert.Empty(t, resp.DirectPlayUrl)
			assert.Contains(t, resp.TranscodeUrl, "hls/master.m3u8")
			assert.Contains(t, resp.TranscodeReasons, "container_damaged")
			assert.Equal(t, "copy", resp.VideoDecision)
			assert.Equal(t, "copy", resp.AudioDecision)
		})
	}
}
