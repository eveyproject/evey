package pluginhost

import (
	"context"
	"errors"
	"unicode/utf8"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/app/historyimport"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	otelcodes "go.opentelemetry.io/otel/codes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// historyIngester applies the records of a running import
// (*historyimport.Service).
type historyIngester interface {
	Ingest(ctx context.Context, pluginID string, records []historyimport.Record) (historyimport.Counts, error)
}

// maxWatchRecordText bounds the free text of a record: it ends in the report.
const maxWatchRecordText = 512

// WithHistoryImport wires the watch history import, enabling
// ImportWatchHistory. Without it that RPC returns Unimplemented.
func (h *HostServer) WithHistoryImport(svc historyIngester) *HostServer {
	h.historyImport = svc
	return h
}

// ImportWatchHistory hands the core a batch of the source server's watch
// records. Accepted only while an import the administrator started is running
// for the calling plugin; the permission is checked by the interceptor.
func (h *HostServer) ImportWatchHistory(ctx context.Context, req *pluginv1.ImportWatchHistoryRequest) (*pluginv1.ImportWatchHistoryResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "pluginhost.ImportWatchHistory")
	defer span.End()
	if h.historyImport == nil {
		return nil, status.Error(codes.Unimplemented, "ImportWatchHistory is not available on this server")
	}
	in := req.GetRecords()
	if len(in) > historyimport.MaxRecordsPerCall {
		return nil, status.Errorf(codes.InvalidArgument, "at most %d records per call, got %d", historyimport.MaxRecordsPerCall, len(in))
	}
	records := make([]historyimport.Record, 0, len(in))
	for _, r := range in {
		rec := historyimport.Record{
			SourceUserID:  r.GetSourceUserId(),
			Kind:          r.GetKind(),
			IDs:           r.GetIds(),
			ShowIDs:       r.GetShowIds(),
			Season:        int(r.GetSeason()),
			Episode:       int(r.GetEpisode()),
			EpisodeEnd:    int(r.GetEpisodeEnd()),
			Title:         clipText(r.GetTitle()),
			OriginalTitle: clipText(r.GetOriginalTitle()),
			Year:          int(r.GetYear()),
			Played:        r.GetPlayed(),
			PositionMs:    r.GetPositionMs(),
			DurationMs:    r.GetDurationMs(),
			PlayCount:     int(r.GetPlayCount()),
			SourceItemID:  clipText(r.GetSourceItemId()),
		}
		// Unset or out of range: unknown, which the core reads as the epoch.
		if ts := r.GetLastPlayedAt(); ts != nil && ts.IsValid() {
			rec.LastPlayedAt = ts.AsTime()
		}
		records = append(records, rec)
	}
	counts, err := h.historyImport.Ingest(ctx, pluginIDFromCtx(ctx), records)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		switch {
		case errors.Is(err, historyimport.ErrNoImportRunning):
			return nil, status.Error(codes.FailedPrecondition, "no history import is running for this plugin: an administrator starts it")
		case errors.Is(err, historyimport.ErrTooManyRecords):
			return nil, status.Errorf(codes.InvalidArgument, "at most %d records per call", historyimport.MaxRecordsPerCall)
		case errors.Is(err, historyimport.ErrUnknownKind):
			return nil, status.Error(codes.InvalidArgument, err.Error()+` (kind is "movie" or "episode")`)
		}
		return nil, status.Error(codes.Internal, "the records could not be written")
	}
	return &pluginv1.ImportWatchHistoryResponse{
		Imported:    int32(counts.Imported),
		Unmatched:   int32(counts.Unmatched),
		SkippedUser: int32(counts.SkippedUser),
		Ignored:     int32(counts.Ignored),
	}, nil
}

// clipText cuts a plugin's text to maxWatchRecordText bytes on a character
// boundary.
func clipText(s string) string {
	if len(s) <= maxWatchRecordText {
		return s
	}
	n := maxWatchRecordText
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
