package grpcapi

import (
	"context"
	"errors"
	"testing"
	"time"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appqoe "github.com/eveyproject/evey/internal/app/qoe"
	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fakeQoESessions struct {
	list    []domainqoe.Summary
	detail  *domainqoe.Detail
	err     error
	since   time.Time
	limit   int
	userID  string
	asked   string
	samples int
}

func (f *fakeQoESessions) ListSessions(_ context.Context, since time.Time, limit int, userID string) ([]domainqoe.Summary, error) {
	f.since, f.limit, f.userID = since, limit, userID
	return f.list, f.err
}

func (f *fakeQoESessions) GetSession(_ context.Context, id string, maxSamples int) (*domainqoe.Detail, error) {
	f.asked, f.samples = id, maxSamples
	if f.err != nil {
		return nil, f.err
	}
	if f.detail == nil {
		return nil, appqoe.ErrSessionNotFound
	}
	return f.detail, nil
}

func failedSummary() domainqoe.Summary {
	started := time.Date(2030, 1, 2, 20, 0, 0, 0, time.UTC)
	ended := started.Add(30 * time.Minute)
	startup := int64(840)
	return domainqoe.Summary{
		Session: domainqoe.Session{
			ID: "ps-1", UserID: "u1", Username: "alice", ProfileID: "p1", ProfileName: "Alice",
			DeviceName: "Living room", DeviceType: "tv", DeviceClass: "android",
			MediaItemID: "m1", MediaTitle: "A film", MediaType: "movie",
			StartedAt: started, EndedAt: &ended, PositionMs: 96000, DurationMs: 7200000,
			PlayMethod: "transcode",
			Served: domainqoe.Served{
				Video: &domainqoe.ServedLeg{Engine: "ffmpeg", Track: -1, Codec: "h264", SourceCodec: "av1", Height: 720, Backend: "qsv", At: started},
				Audio: &domainqoe.ServedLeg{Engine: "mkvgo", Copy: true, Track: 1, Codec: "aac", Channels: 2, At: started},
			},
			Decisions: []domainqoe.Decision{
				{At: started, Video: "copy", Audio: "copy", VideoEngine: "mkvgo"},
				{At: started.Add(time.Minute), Video: "transcode", Audio: "copy", Cause: "copy_rung_unavailable", TopRungHeight: 720,
					Ceiling: &domainqoe.Ceiling{SourceClass: "av1/1080p", MaxHeight: 720, Capped: true}},
			},
		},
		Stats: domainqoe.Stats{
			Samples: 7, StarvedSamples: 1, BufferMinMs: new(4000), EncodedAvgKbps: new(3200),
			QualityChanges: 2, StartupMs: &startup, Stalls: 2, StallTotalMs: 2850, StallLongestMs: 2350,
			Fatals: 1, FatalCode: "hls:http_404",
		},
	}
}

func TestQoESessionHandler_ListMapsTheSummaryAndTheFailure(t *testing.T) {
	fake := &fakeQoESessions{list: []domainqoe.Summary{failedSummary()}}
	h := &qoeSessionHandler{svc: fake}
	since := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)

	resp, err := h.ListQoESessions(context.Background(), &eveyv1.ListQoESessionsRequest{Since: timestamppb.New(since), Limit: 20, UserId: "u1"})
	require.NoError(t, err)
	assert.Equal(t, since, fake.since)
	assert.Equal(t, 20, fake.limit)
	assert.Equal(t, "u1", fake.userID)
	require.Len(t, resp.Sessions, 1)
	s := resp.Sessions[0]
	assert.Equal(t, "ps-1", s.SessionId)
	assert.Equal(t, "alice", s.Username)
	assert.Equal(t, "Living room", s.Device.Name)
	assert.Equal(t, "android", s.Device.Class)
	assert.False(t, s.Active, "an ended session")
	require.NotNil(t, s.EndedAt)
	assert.Equal(t, int32(1), s.Stats.Fatals)
	assert.Equal(t, "hls:http_404", s.Stats.FatalCode)
	assert.Equal(t, int32(2), s.Stats.Stalls)
	assert.Equal(t, int64(2850), s.Stats.StallTotalMs)
	assert.Equal(t, int64(840), s.Stats.GetStartupMs())
	assert.Equal(t, int32(4000), s.Stats.GetBufferMinMs())
	assert.Nil(t, s.Stats.BufferMaxMs, "a figure the players did not report stays absent")
	require.Len(t, s.Decisions, 2)
	assert.Equal(t, "transcode", s.Decision.Video, "decision is the latest")
	assert.True(t, s.Decision.QoeCeiling.Capped)
	require.NotNil(t, s.ServedVideo)
	assert.Equal(t, "ffmpeg", s.ServedVideo.Engine)
	assert.Equal(t, int32(-1), s.ServedVideo.Track)
	assert.Equal(t, "av1", s.ServedVideo.SourceCodec)
	assert.Equal(t, int32(720), s.ServedVideo.Height)
	assert.Equal(t, "qsv", s.ServedVideo.Backend)
	require.NotNil(t, s.ServedAudio)
	assert.True(t, s.ServedAudio.Copy)
	assert.Equal(t, int32(1), s.ServedAudio.Track)
	assert.Equal(t, int32(2), s.ServedAudio.Channels)

	// No since: the service picks the window.
	_, err = h.ListQoESessions(context.Background(), &eveyv1.ListQoESessionsRequest{})
	require.NoError(t, err)
	assert.True(t, fake.since.IsZero())
}

func TestQoESessionHandler_GetMapsTheTimeline(t *testing.T) {
	at := time.Date(2030, 1, 2, 20, 10, 0, 0, time.UTC)
	fake := &fakeQoESessions{detail: &domainqoe.Detail{
		Summary: failedSummary(),
		Marks: []domainqoe.Mark{
			{Kind: domainqoe.MarkStall, At: at, DurationMs: 7400, PositionMs: 95900},
			{Kind: domainqoe.MarkFatal, At: at, DurationMs: 7400, PositionMs: 96000, Code: "hls:http_404"},
		},
		QualityChanges:   []domainqoe.QualityChange{{At: at, FromVariant: 0, ToVariant: 1, EncodedKbps: new(5000)}},
		Samples:          []domainqoe.Sample{{At: at, ObjectType: "v", Variant: new(1), Segment: new(4), Starved: true}},
		SamplesTruncated: true,
	}}
	h := &qoeSessionHandler{svc: fake}

	resp, err := h.GetQoESession(context.Background(), &eveyv1.GetQoESessionRequest{SessionId: "ps-1", MaxSamples: 3})
	require.NoError(t, err)
	assert.Equal(t, "ps-1", fake.asked)
	assert.Equal(t, 3, fake.samples)
	require.Len(t, resp.Marks, 2)
	assert.Equal(t, "fatal", resp.Marks[1].Kind)
	assert.Equal(t, "hls:http_404", resp.Marks[1].Code)
	assert.Equal(t, int64(96000), resp.Marks[1].PositionMs)
	assert.Empty(t, resp.Marks[0].Code)
	require.Len(t, resp.QualityChanges, 1)
	assert.Equal(t, int32(5000), resp.QualityChanges[0].GetEncodedKbps())
	require.Len(t, resp.Samples, 1)
	assert.True(t, resp.Samples[0].Starved)
	assert.Equal(t, int32(4), resp.Samples[0].GetSegment())
	assert.Nil(t, resp.Samples[0].BufferMs)
	assert.True(t, resp.SamplesTruncated)
	assert.Equal(t, int32(1), resp.Session.Stats.Fatals)
}

func TestQoESessionHandler_Errors(t *testing.T) {
	ctx := context.Background()

	_, err := (&qoeSessionHandler{}).ListQoESessions(ctx, &eveyv1.ListQoESessionsRequest{})
	assert.Equal(t, codes.Unavailable, status.Code(err), "not wired")
	_, err = (&qoeSessionHandler{}).GetQoESession(ctx, &eveyv1.GetQoESessionRequest{SessionId: "ps-1"})
	assert.Equal(t, codes.Unavailable, status.Code(err))
	unwired := &qoeSessionHandler{svc: qoeSessionReaderFrom(nil)}
	_, err = unwired.ListQoESessions(ctx, &eveyv1.ListQoESessionsRequest{})
	assert.Equal(t, codes.Unavailable, status.Code(err), "a nil service stays a nil reader, not a typed nil")

	h := &qoeSessionHandler{svc: &fakeQoESessions{}}
	_, err = h.GetQoESession(ctx, &eveyv1.GetQoESessionRequest{})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = h.GetQoESession(ctx, &eveyv1.GetQoESessionRequest{SessionId: "ps-unknown"})
	assert.Equal(t, codes.NotFound, status.Code(err))

	broken := &qoeSessionHandler{svc: &fakeQoESessions{err: errors.New("db down: host=10.0.0.5")}}
	_, err = broken.ListQoESessions(ctx, &eveyv1.ListQoESessionsRequest{})
	assert.Equal(t, codes.Internal, status.Code(err))
	assert.NotContains(t, err.Error(), "10.0.0.5", "the store's error stays in the logs")
	_, err = broken.GetQoESession(ctx, &eveyv1.GetQoESessionRequest{SessionId: "ps-1"})
	assert.Equal(t, codes.Internal, status.Code(err))
}
