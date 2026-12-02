package grpcapi

import (
	"context"
	"errors"
	"time"

	otelcodes "go.opentelemetry.io/otel/codes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appqoe "github.com/eveyproject/evey/internal/app/qoe"
	"github.com/eveyproject/evey/internal/domain/playback"
	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// qoeSessionReader is the slice of appqoe.SessionService the handler reads.
type qoeSessionReader interface {
	ListSessions(ctx context.Context, since time.Time, limit int, userID string) ([]domainqoe.Summary, error)
	GetSession(ctx context.Context, sessionID string, maxSamples int) (*domainqoe.Detail, error)
}

// qoeSessionReaderFrom keeps an unwired service a nil interface, so the
// handler's nil guard answers Unavailable instead of calling a nil pointer.
func qoeSessionReaderFrom(svc *appqoe.SessionService) qoeSessionReader {
	if svc == nil {
		return nil
	}
	return svc
}

// qoeSessionHandler serves QoESessionService: admin only (MethodRoles), and
// the qoe:read scope for an API key (APIKeyScopeFor).
type qoeSessionHandler struct {
	eveyv1.UnimplementedQoESessionServiceServer
	svc qoeSessionReader
}

func (h *qoeSessionHandler) ListQoESessions(ctx context.Context, req *eveyv1.ListQoESessionsRequest) (*eveyv1.ListQoESessionsResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.qoe.ListQoESessions")
	defer span.End()
	if h.svc == nil {
		return nil, status.Error(codes.Unavailable, "qoe sessions are not available")
	}
	var since time.Time
	if req.GetSince() != nil {
		since = req.GetSince().AsTime()
	}
	list, err := h.svc.ListSessions(ctx, since, int(req.GetLimit()), req.GetUserId())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, internalError(ctx, "list qoe sessions", err)
	}
	resp := &eveyv1.ListQoESessionsResponse{Sessions: make([]*eveyv1.QoESession, 0, len(list))}
	for i := range list {
		resp.Sessions = append(resp.Sessions, qoeSessionToProto(&list[i]))
	}
	return resp, nil
}

func (h *qoeSessionHandler) GetQoESession(ctx context.Context, req *eveyv1.GetQoESessionRequest) (*eveyv1.GetQoESessionResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.qoe.GetQoESession")
	defer span.End()
	if h.svc == nil {
		return nil, status.Error(codes.Unavailable, "qoe sessions are not available")
	}
	if req.GetSessionId() == "" {
		return nil, status.Error(codes.InvalidArgument, "session_id is required")
	}
	d, err := h.svc.GetSession(ctx, req.GetSessionId(), int(req.GetMaxSamples()))
	if errors.Is(err, appqoe.ErrSessionNotFound) {
		return nil, status.Error(codes.NotFound, "session not found")
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, internalError(ctx, "get qoe session", err)
	}
	resp := &eveyv1.GetQoESessionResponse{
		Session:          qoeSessionToProto(&d.Summary),
		Marks:            make([]*eveyv1.QoEMark, 0, len(d.Marks)),
		QualityChanges:   make([]*eveyv1.QoEQualityChange, 0, len(d.QualityChanges)),
		Samples:          make([]*eveyv1.QoESample, 0, len(d.Samples)),
		SamplesTruncated: d.SamplesTruncated,
	}
	for _, m := range d.Marks {
		resp.Marks = append(resp.Marks, &eveyv1.QoEMark{
			Kind: string(m.Kind), At: timestamppb.New(m.At), DurationMs: m.DurationMs, PositionMs: m.PositionMs, Code: m.Code,
		})
	}
	for _, c := range d.QualityChanges {
		resp.QualityChanges = append(resp.QualityChanges, &eveyv1.QoEQualityChange{
			At: timestamppb.New(c.At), FromVariant: int32(c.FromVariant), ToVariant: int32(c.ToVariant), EncodedKbps: int32Ptr(c.EncodedKbps),
		})
	}
	for _, s := range d.Samples {
		resp.Samples = append(resp.Samples, &eveyv1.QoESample{
			At: timestamppb.New(s.At), ObjectType: s.ObjectType,
			Variant: int32Ptr(s.Variant), Segment: int32Ptr(s.Segment), BufferMs: int32Ptr(s.BufferMs),
			EncodedKbps: int32Ptr(s.EncodedKbps), MeasuredKbps: int32Ptr(s.MeasuredKbps), TopKbps: int32Ptr(s.TopKbps),
			Starved: s.Starved, Startup: s.Startup,
		})
	}
	return resp, nil
}

func qoeSessionToProto(s *domainqoe.Summary) *eveyv1.QoESession {
	ses, st := &s.Session, &s.Stats
	out := &eveyv1.QoESession{
		SessionId:   ses.ID,
		UserId:      ses.UserID,
		Username:    ses.Username,
		ProfileId:   ses.ProfileID,
		ProfileName: ses.ProfileName,
		Device:      &eveyv1.QoEDevice{Name: ses.DeviceName, Type: ses.DeviceType, Class: ses.DeviceClass},
		Media: &eveyv1.QoEMedia{
			Id: ses.MediaItemID, Title: ses.MediaTitle, Type: ses.MediaType,
			SeriesTitle: ses.SeriesTitle, SeasonNumber: int32(ses.SeasonNumber), EpisodeNumber: int32(ses.EpisodeNumber),
		},
		StartedAt:   timestamppb.New(ses.StartedAt),
		Active:      ses.EndedAt == nil,
		PositionMs:  ses.PositionMs,
		DurationMs:  ses.DurationMs,
		PlayMethod:  ses.PlayMethod,
		ServedVideo: servedLegToProto((*playback.ServedLeg)(ses.Served.Video)),
		ServedAudio: servedLegToProto((*playback.ServedLeg)(ses.Served.Audio)),
		Stats: &eveyv1.QoEStats{
			Samples:         int32(st.Samples),
			StarvedSamples:  int32(st.StarvedSamples),
			FirstSampleAt:   timePtrToProto(st.FirstSampleAt),
			LastSampleAt:    timePtrToProto(st.LastSampleAt),
			BufferMinMs:     int32Ptr(st.BufferMinMs),
			BufferAvgMs:     int32Ptr(st.BufferAvgMs),
			BufferMaxMs:     int32Ptr(st.BufferMaxMs),
			EncodedAvgKbps:  int32Ptr(st.EncodedAvgKbps),
			EncodedMinKbps:  int32Ptr(st.EncodedMinKbps),
			EncodedMaxKbps:  int32Ptr(st.EncodedMaxKbps),
			MeasuredAvgKbps: int32Ptr(st.MeasuredAvgKbps),
			MeasuredMinKbps: int32Ptr(st.MeasuredMinKbps),
			TopKbps:         int32Ptr(st.TopKbps),
			QualityChanges:  int32(st.QualityChanges),
			StartupMs:       st.StartupMs,
			Stalls:          int32(st.Stalls),
			StallTotalMs:    st.StallTotalMs,
			StallLongestMs:  st.StallLongestMs,
			Fatals:          int32(st.Fatals),
			FatalCode:       st.FatalCode,
		},
	}
	if ses.EndedAt != nil {
		out.EndedAt = timestamppb.New(*ses.EndedAt)
	}
	for i := range ses.Decisions {
		out.Decisions = append(out.Decisions, qoeDecisionToProto(&ses.Decisions[i]))
	}
	if n := len(out.Decisions); n > 0 {
		out.Decision = out.Decisions[n-1]
	}
	return out
}

func qoeDecisionToProto(d *domainqoe.Decision) *eveyv1.QoEDecision {
	pd := &eveyv1.QoEDecision{
		At: timestamppb.New(d.At), Video: d.Video, Audio: d.Audio, Reasons: d.Reasons, Cause: d.Cause,
		VideoEngine: d.VideoEngine, AudioEngine: d.AudioEngine,
		SourceHeight: int32(d.SourceHeight), TopRungHeight: int32(d.TopRungHeight),
	}
	if c := d.Ceiling; c != nil {
		pd.QoeCeiling = &eveyv1.QoECeiling{
			SourceClass: c.SourceClass, MaxHeight: int32(c.MaxHeight), StarvedRatio: c.StarvedRatio,
			Samples: int32(c.Samples), AppliedAt: timestamppb.New(c.AppliedAt), ExpiresAt: timestamppb.New(c.ExpiresAt),
			Capped: c.Capped,
		}
	}
	return pd
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	i := int32(*v)
	return &i
}

func timePtrToProto(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}
