package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/playback"
	"github.com/eveyproject/evey/internal/domain/qoe"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// qoeFixture is two accounts with a profile each and one movie.
type qoeFixture struct {
	db       *sql.DB
	repo     *postgres.PlaySessionQoERepo
	sessions *postgres.PlaySessionRepository
	events   *postgres.PlaybackQoERepo
}

func newQoEFixture(t *testing.T) (*qoeFixture, context.Context) {
	t.Helper()
	db, cleanup := testhelpers.StartPostgres(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	users := postgres.NewUserRepository(db)
	profiles := postgres.NewProfileRepository(db)
	for _, id := range []string{"qa", "qb"} {
		u := newTestUser(id)
		require.NoError(t, users.Create(ctx, u))
		require.NoError(t, profiles.Create(ctx, newTestProfile("p"+id, u.ID)))
	}
	lib := newTestLibrary("qlib")
	require.NoError(t, postgres.NewLibraryRepository(db).Create(ctx, lib))
	items := postgres.NewMediaItemRepository(db)
	require.NoError(t, items.Create(ctx, newTestMediaItem("qmovie", lib.ID)))
	require.NoError(t, items.Create(ctx, newTestMediaItem("qother", lib.ID)))
	return &qoeFixture{
		db:       db,
		repo:     postgres.NewPlaySessionQoERepo(db),
		sessions: postgres.NewPlaySessionRepository(db),
		events:   postgres.NewPlaybackQoERepo(db),
	}, ctx
}

func (f *qoeFixture) session(t *testing.T, ctx context.Context, id, profileID string, startedAgo time.Duration) {
	t.Helper()
	s := newTestPlaySession(id, profileID, "qmovie")
	s.StartedAt = time.Now().UTC().Add(-startedAgo).Truncate(time.Millisecond)
	require.NoError(t, f.sessions.Create(ctx, s))
}

func (f *qoeFixture) endSession(t *testing.T, id string, ago time.Duration) {
	t.Helper()
	_, err := f.db.Exec(`UPDATE play_sessions SET ended_at = NOW() - $2::interval WHERE id = $1`, id, fmt.Sprintf("%d seconds", int(ago.Seconds())))
	require.NoError(t, err)
}

func sessionIDs(list []qoe.Summary) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, s.Session.ID)
	}
	return out
}

func TestPlaySessionQoERepo_ListSessions_WindowUserFilterOrderAndLimit(t *testing.T) {
	f, ctx := newQoEFixture(t)
	f.session(t, ctx, "ps-old", "pqa", 72*time.Hour)
	f.session(t, ctx, "ps-a1", "pqa", 2*time.Hour)
	f.session(t, ctx, "ps-a2", "pqa", time.Hour)
	f.session(t, ctx, "ps-b1", "pqb", 30*time.Minute)
	f.endSession(t, "ps-a1", 90*time.Minute)
	since := time.Now().Add(-24 * time.Hour)

	all, err := f.repo.ListSessions(ctx, qoe.ListFilter{Since: since})
	require.NoError(t, err)
	assert.Equal(t, []string{"ps-b1", "ps-a2", "ps-a1"}, sessionIDs(all), "newest first, the 3-day-old one outside the window")
	a1 := all[2].Session
	assert.Equal(t, "qa", a1.UserID)
	assert.Equal(t, "user_qa", a1.Username)
	assert.Equal(t, "pqa", a1.ProfileID)
	assert.Equal(t, "Profile pqa", a1.ProfileName)
	assert.Equal(t, "Movie qmovie", a1.MediaTitle)
	assert.Equal(t, "TestDevice", a1.DeviceName)
	require.NotNil(t, a1.EndedAt)
	assert.Nil(t, all[1].Session.EndedAt)
	// No CMCD and no mark: zeros, absent figures.
	assert.Equal(t, 0, all[0].Stats.Samples)
	assert.Nil(t, all[0].Stats.BufferMinMs)
	assert.Nil(t, all[0].Stats.StartupMs)

	mine, err := f.repo.ListSessions(ctx, qoe.ListFilter{Since: since, UserID: "qa"})
	require.NoError(t, err)
	assert.Equal(t, []string{"ps-a2", "ps-a1"}, sessionIDs(mine))

	none, err := f.repo.ListSessions(ctx, qoe.ListFilter{Since: since, UserID: "nobody"})
	require.NoError(t, err)
	assert.Empty(t, none)

	two, err := f.repo.ListSessions(ctx, qoe.ListFilter{Since: since, Limit: 2})
	require.NoError(t, err)
	assert.Equal(t, []string{"ps-b1", "ps-a2"}, sessionIDs(two))
}

func TestPlaySessionQoERepo_ListSessions_CarriesTheServedLegs(t *testing.T) {
	f, ctx := newQoEFixture(t)
	f.session(t, ctx, "ps-served", "pqa", time.Hour)
	at := time.Now().UTC().Truncate(time.Millisecond)
	ok, err := f.sessions.SetServed(ctx, "ps-served", playback.Served{
		Video: &playback.ServedLeg{Engine: playback.EngineFFmpeg, Track: -1, Codec: "h264", SourceCodec: "hevc", Width: 1920, Height: 1080, Backend: "vaapi", At: at},
		Audio: &playback.ServedLeg{Engine: playback.EngineMkvgo, Copy: true, Track: 2, Codec: "aac", Channels: 6, At: at},
	})
	require.NoError(t, err)
	require.True(t, ok)

	list, err := f.repo.ListSessions(ctx, qoe.ListFilter{Since: time.Now().Add(-24 * time.Hour)})
	require.NoError(t, err)
	require.Len(t, list, 1)
	served := list[0].Session.Served
	require.NotNil(t, served.Video)
	require.NotNil(t, served.Audio)
	assert.Equal(t, qoe.ServedLeg{Engine: "ffmpeg", Track: -1, Codec: "h264", SourceCodec: "hevc", Width: 1920, Height: 1080, Backend: "vaapi", At: served.Video.At}, *served.Video)
	assert.True(t, at.Equal(served.Video.At))
	assert.Equal(t, qoe.ServedLeg{Engine: "mkvgo", Copy: true, Track: 2, Codec: "aac", Channels: 6, At: served.Audio.At}, *served.Audio)
}

func TestPlaySessionQoERepo_ListSessions_LimitPast200IsHeldTo200(t *testing.T) {
	f, ctx := newQoEFixture(t)
	_, err := f.db.Exec(`INSERT INTO play_sessions (id, profile_id, media_item_id, started_at)
		SELECT 'ps-bulk-' || g, 'pqa', 'qmovie', NOW() - (g || ' seconds')::interval FROM generate_series(1, 260) g`)
	require.NoError(t, err)
	since := time.Now().Add(-24 * time.Hour)

	for limit, want := range map[int]int{1000: 200, 201: 200, 200: 200, 0: 50, -3: 50, 7: 7} {
		got, err := f.repo.ListSessions(ctx, qoe.ListFilter{Since: since, Limit: limit})
		require.NoError(t, err)
		assert.Lenf(t, got, want, "limit %d", limit)
	}
}

// One session's CMCD records: a manifest, five video segments moving 0, 0,
// 1, 1, 0 on the ladder (two rung changes), and an audio segment of another
// variant between the two rung-1 segments, which is no rung change.
func (f *qoeFixture) seedCMCD(t *testing.T, ctx context.Context, sessionID string) {
	t.Helper()
	rows := []postgres.QoEEventRow{
		{SessionID: sessionID, ObjectType: "m", Startup: true, DeviceClass: "android"},
		{SessionID: sessionID, ObjectType: "v", VariantIdx: new(0), SegmentIdx: new(1), BufferLengthMs: new(6000), EncodedKbps: new(2000), MeasuredKbps: new(9000), TopBitrateKbps: new(5000), DeviceClass: "android"},
		{SessionID: sessionID, ObjectType: "v", VariantIdx: new(0), SegmentIdx: new(2), BufferLengthMs: new(8000), EncodedKbps: new(2000), MeasuredKbps: new(7000), TopBitrateKbps: new(5000), DeviceClass: "android"},
		{SessionID: sessionID, ObjectType: "v", VariantIdx: new(1), SegmentIdx: new(3), BufferLengthMs: new(10000), EncodedKbps: new(5000), MeasuredKbps: new(3000), TopBitrateKbps: new(5000), BufferStarved: true, DeviceClass: "android"},
		{SessionID: sessionID, ObjectType: "a", VariantIdx: new(3), SegmentIdx: new(1), BufferLengthMs: new(1), EncodedKbps: new(128), DeviceClass: "android"},
		{SessionID: sessionID, ObjectType: "v", VariantIdx: new(1), SegmentIdx: new(4), BufferLengthMs: new(12000), EncodedKbps: new(5000), DeviceClass: "web-chromium"},
		{SessionID: sessionID, ObjectType: "v", VariantIdx: new(0), SegmentIdx: new(5), BufferLengthMs: new(4000), EncodedKbps: new(2000), DeviceClass: "android"},
		// Another session's record never counts here.
		{SessionID: "ps-elsewhere", ObjectType: "v", VariantIdx: new(4), SegmentIdx: new(1), BufferLengthMs: new(1), EncodedKbps: new(1), BufferStarved: true},
	}
	for _, r := range rows {
		require.NoError(t, f.events.Insert(ctx, r))
	}
}

func TestPlaySessionQoERepo_StatsAndDetail(t *testing.T) {
	f, ctx := newQoEFixture(t)
	f.session(t, ctx, "ps-1", "pqa", 10*time.Minute)
	f.seedCMCD(t, ctx, "ps-1")
	now := time.Now().UTC()
	for i, m := range []qoe.Mark{
		{Kind: qoe.MarkStartup, DurationMs: 840, PositionMs: 0},
		{Kind: qoe.MarkStall, DurationMs: 2350, PositionMs: 61500},
		{Kind: qoe.MarkStall, DurationMs: 500, PositionMs: 70000},
		{Kind: qoe.MarkFatal, DurationMs: 7400, PositionMs: 95900, Code: "hls:fragLoadError"},
		{Kind: qoe.MarkFatal, DurationMs: 0, PositionMs: 96000, Code: "hls:http_404"},
	} {
		m.At = now.Add(time.Duration(i) * time.Second)
		ok, err := f.repo.RecordMark(ctx, "pqa", "qmovie", "ps-1", m)
		require.NoError(t, err)
		require.True(t, ok)
	}

	d, err := f.repo.GetSession(ctx, "ps-1", 100)
	require.NoError(t, err)
	require.NotNil(t, d)
	st := d.Stats
	assert.Equal(t, 7, st.Samples, "the manifest, five video and one audio record")
	assert.Equal(t, 1, st.StarvedSamples)
	require.NotNil(t, st.BufferMinMs)
	assert.Equal(t, 4000, *st.BufferMinMs, "video segments only: the audio record's 1 ms is not the video buffer")
	assert.Equal(t, 8000, *st.BufferAvgMs)
	assert.Equal(t, 12000, *st.BufferMaxMs)
	assert.Equal(t, 3200, *st.EncodedAvgKbps)
	assert.Equal(t, 2000, *st.EncodedMinKbps)
	assert.Equal(t, 5000, *st.EncodedMaxKbps)
	assert.Equal(t, 6333, *st.MeasuredAvgKbps)
	assert.Equal(t, 3000, *st.MeasuredMinKbps)
	assert.Equal(t, 5000, *st.TopKbps)
	assert.Equal(t, 2, st.QualityChanges, "0 to 1 and 1 back to 0; the audio record between them is no change")
	assert.Equal(t, "android", d.Session.DeviceClass)
	require.NotNil(t, st.StartupMs)
	assert.Equal(t, int64(840), *st.StartupMs)
	assert.Equal(t, 2, st.Stalls)
	assert.Equal(t, int64(2850), st.StallTotalMs)
	assert.Equal(t, int64(2350), st.StallLongestMs)
	assert.Equal(t, 2, st.Fatals)
	assert.Equal(t, "hls:http_404", st.FatalCode, "the last failure's code")

	require.Len(t, d.Marks, 5)
	assert.Equal(t, qoe.MarkStall, d.Marks[1].Kind)
	assert.Equal(t, int64(61500), d.Marks[1].PositionMs)
	assert.Empty(t, d.Marks[1].Code)
	assert.Equal(t, qoe.MarkFatal, d.Marks[3].Kind)
	assert.Equal(t, "hls:fragLoadError", d.Marks[3].Code)
	assert.Equal(t, int64(95900), d.Marks[3].PositionMs)
	assert.Equal(t, int64(7400), d.Marks[3].DurationMs)

	require.Len(t, d.QualityChanges, 2)
	assert.Equal(t, [2]int{0, 1}, [2]int{d.QualityChanges[0].FromVariant, d.QualityChanges[0].ToVariant})
	assert.Equal(t, 5000, *d.QualityChanges[0].EncodedKbps)
	assert.Equal(t, [2]int{1, 0}, [2]int{d.QualityChanges[1].FromVariant, d.QualityChanges[1].ToVariant})

	assert.Len(t, d.Samples, 7)
	assert.False(t, d.SamplesTruncated)
	assert.Equal(t, "m", d.Samples[0].ObjectType, "oldest first")

	cut, err := f.repo.GetSession(ctx, "ps-1", 3)
	require.NoError(t, err)
	require.Len(t, cut.Samples, 3)
	assert.True(t, cut.SamplesTruncated)
	assert.Equal(t, []string{"a", "v", "v"}, []string{cut.Samples[0].ObjectType, cut.Samples[1].ObjectType, cut.Samples[2].ObjectType}, "the most recent kept")
	assert.Equal(t, []int{1, 4, 5}, []int{*cut.Samples[0].Segment, *cut.Samples[1].Segment, *cut.Samples[2].Segment})

	// The list carries the same summary, failure indicator included.
	list, err := f.repo.ListSessions(ctx, qoe.ListFilter{Since: time.Now().Add(-time.Hour)})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, 2, list[0].Stats.Fatals)
	assert.Equal(t, "hls:http_404", list[0].Stats.FatalCode)
	assert.Equal(t, 2, list[0].Stats.QualityChanges)
	assert.Equal(t, 2, list[0].Stats.Stalls)

	missing, err := f.repo.GetSession(ctx, "ps-unknown", 10)
	require.NoError(t, err)
	assert.Nil(t, missing)
}

func TestPlaySessionQoERepo_RecordMark_OnlyOwnRecentSession(t *testing.T) {
	f, ctx := newQoEFixture(t)
	f.session(t, ctx, "ps-live", "pqa", 10*time.Minute)
	f.session(t, ctx, "ps-just-ended", "pqa", 20*time.Minute)
	f.session(t, ctx, "ps-long-ended", "pqa", time.Hour)
	f.endSession(t, "ps-just-ended", 2*time.Minute)
	f.endSession(t, "ps-long-ended", 10*time.Minute)
	stall := qoe.Mark{Kind: qoe.MarkStall, At: time.Now(), DurationMs: 900, PositionMs: 1000}

	for _, c := range []struct {
		name                    string
		profile, media, session string
		want                    bool
	}{
		{"own live session", "pqa", "qmovie", "ps-live", true},
		{"ended under five minutes ago", "pqa", "qmovie", "ps-just-ended", true},
		{"ended over five minutes ago", "pqa", "qmovie", "ps-long-ended", false},
		{"another profile's session", "pqb", "qmovie", "ps-live", false},
		{"another media", "pqa", "qother", "ps-live", false},
		{"unknown session", "pqa", "qmovie", "ps-nope", false},
	} {
		ok, err := f.repo.RecordMark(ctx, c.profile, c.media, c.session, stall)
		require.NoError(t, err, c.name)
		assert.Equal(t, c.want, ok, c.name)
	}
	var n int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM play_session_marks WHERE session_id = 'ps-long-ended'`).Scan(&n))
	assert.Zero(t, n)
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM play_session_marks`).Scan(&n))
	assert.Equal(t, 2, n)
}

func TestPlaySessionQoERepo_RecordMark_StopsAtTheSessionCap(t *testing.T) {
	f, ctx := newQoEFixture(t)
	f.session(t, ctx, "ps-loop", "pqa", time.Minute)
	_, err := f.db.Exec(`INSERT INTO play_session_marks (session_id, kind, duration_ms)
		SELECT 'ps-loop', 'stall', 200 FROM generate_series(1, 499)`)
	require.NoError(t, err)
	m := qoe.Mark{Kind: qoe.MarkFatal, At: time.Now(), Code: "hls:x"}
	ok, err := f.repo.RecordMark(ctx, "pqa", "qmovie", "ps-loop", m)
	require.NoError(t, err)
	assert.True(t, ok, "the 500th mark goes in")
	ok, err = f.repo.RecordMark(ctx, "pqa", "qmovie", "ps-loop", m)
	require.NoError(t, err)
	assert.False(t, ok, "the 501st does not")
}

func TestPlaySessionQoERepo_RecordDecision_AppendsChangesOnly(t *testing.T) {
	f, ctx := newQoEFixture(t)
	f.session(t, ctx, "ps-d", "pqa", 5*time.Minute)
	copyDec := qoe.Decision{At: time.Now(), Video: "copy", Audio: "copy", Reasons: []string{"container_incompatible"}, VideoEngine: "mkvgo"}
	ok, err := f.repo.RecordDecision(ctx, "pqa", "qmovie", copyDec)
	require.NoError(t, err)
	require.True(t, ok)
	again := copyDec
	again.At = time.Now().Add(time.Second)
	_, err = f.repo.RecordDecision(ctx, "pqa", "qmovie", again)
	require.NoError(t, err)
	tr := qoe.Decision{At: time.Now().Add(2 * time.Second), Video: "transcode", Audio: "copy", Cause: "copy_rung_unavailable", TopRungHeight: 720,
		Ceiling: &qoe.Ceiling{SourceClass: "av1/1080p", MaxHeight: 720, Capped: true}}
	_, err = f.repo.RecordDecision(ctx, "pqa", "qmovie", tr)
	require.NoError(t, err)

	d, err := f.repo.GetSession(ctx, "ps-d", 10)
	require.NoError(t, err)
	require.Len(t, d.Session.Decisions, 2, "the repeated decision is not added")
	assert.Equal(t, "copy", d.Session.Decisions[0].Video)
	last := d.Session.Decision()
	require.NotNil(t, last)
	assert.Equal(t, "transcode", last.Video)
	assert.Equal(t, "copy_rung_unavailable", last.Cause)
	require.NotNil(t, last.Ceiling)
	assert.True(t, last.Ceiling.Capped)

	// No live session for that profile and media: nothing to write on.
	f.endSession(t, "ps-d", 0)
	ok, err = f.repo.RecordDecision(ctx, "pqa", "qmovie", copyDec)
	require.NoError(t, err)
	assert.False(t, ok)
}
