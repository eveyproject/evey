package pluginhost

import (
	"context"
	"errors"
	"math"
	"time"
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
	IngestBatch(ctx context.Context, pluginID, sourceID string, records []historyimport.Record, playlists []historyimport.Playlist) (historyimport.Counts, error)
}

const (
	// maxWatchRecordText bounds the free text of a record: it ends in the report.
	maxWatchRecordText = 512
	// maxSourceFiles bounds the files of a record, maxSourcePath a path.
	maxSourceFiles = 16
	maxSourcePath  = 4096
	// maxExactDouble is the largest integer a double holds exactly (2^53).
	maxExactDouble = 1 << 53
)

// WithHistoryImport wires the watch history import, enabling
// ImportWatchHistory. Without it that RPC returns Unimplemented.
func (h *HostServer) WithHistoryImport(svc historyIngester) *HostServer {
	h.historyImport = svc
	return h
}

// ImportWatchHistory hands the core a batch of the source server's watch
// records. Accepted only while an import the administrator started is running
// for the calling plugin and for the source req.source_id names; the
// permission is checked by the interceptor.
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
	pls := req.GetPlaylists()
	if len(pls) > historyimport.MaxPlaylistsPerCall {
		return nil, status.Errorf(codes.InvalidArgument, "at most %d playlists per call, got %d", historyimport.MaxPlaylistsPerCall, len(pls))
	}
	records := make([]historyimport.Record, 0, len(in))
	for _, r := range in {
		records = append(records, watchRecord(r))
	}
	playlists := make([]historyimport.Playlist, 0, len(pls))
	for _, pl := range pls {
		items := pl.GetItems()
		if len(items) > historyimport.MaxPlaylistItems {
			return nil, status.Errorf(codes.InvalidArgument, "at most %d items per playlist, got %d", historyimport.MaxPlaylistItems, len(items))
		}
		out := historyimport.Playlist{
			SourceUserID: pl.GetSourceUserId(),
			ID:           clipText(pl.GetId()),
			Name:         clipText(pl.GetName()),
			Items:        make([]historyimport.Record, 0, len(items)),
		}
		for _, it := range items {
			out.Items = append(out.Items, watchRecord(it))
		}
		playlists = append(playlists, out)
	}
	counts, err := h.historyImport.IngestBatch(ctx, pluginIDFromCtx(ctx), req.GetSourceId(), records, playlists)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		switch {
		case errors.Is(err, historyimport.ErrNoImportRunning):
			return nil, status.Error(codes.FailedPrecondition, "no history import is running for this plugin: an administrator starts it")
		case errors.Is(err, historyimport.ErrSourceMismatch):
			return nil, status.Error(codes.FailedPrecondition, "source_id is not the source of the running history import (the history.export payload names it)")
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

// watchRecord converts a plugin's record, its text bounded.
func watchRecord(r *pluginv1.WatchRecord) historyimport.Record {
	return historyimport.Record{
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
		PositionMs:    int64(r.GetPositionMs()),
		DurationMs:    int64(r.GetDurationMs()),
		PlayCount:     int(r.GetPlayCount()),
		LastPlayedAt:  playedAt(r.GetLastPlayedAt()),
		SourceItemID:  clipText(r.GetSourceItemId()),
		Files:         sourceFiles(r.GetFiles()),
		Favorite:      r.GetFavorite(),
		Rating:        int(r.GetRating()),
	}
}

// clipText cuts a plugin's text to maxWatchRecordText bytes on a character
// boundary.
func clipText(s string) string { return clipTo(s, maxWatchRecordText) }

// clipTo cuts s to n bytes on a character boundary.
func clipTo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// playedAt reads an RFC 3339 date; empty or unparsable is unknown, which the
// core reads as the epoch.
func playedAt(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// boundedPath drops a path over maxSourcePath: a cut path names another file.
func boundedPath(p string) string {
	if len(p) > maxSourcePath || !utf8.ValidString(p) {
		return ""
	}
	return p
}

// sourceFiles converts a record's files, bounded. A size that is not a
// whole number of bytes a double holds exactly is unknown.
func sourceFiles(in []*pluginv1.SourceFile) []historyimport.SourceFile {
	if len(in) == 0 {
		return nil
	}
	in = in[:min(len(in), maxSourceFiles)]
	out := make([]historyimport.SourceFile, 0, len(in))
	for _, f := range in {
		sf := historyimport.SourceFile{
			Path:         boundedPath(f.GetPath()),
			RelativePath: boundedPath(f.GetLibraryRelativePath()),
		}
		if v := f.GetSizeBytes(); v > 0 && v <= maxExactDouble && v == math.Trunc(v) {
			sf.Size = int64(v)
		}
		if sf.Path == "" && sf.RelativePath == "" {
			continue
		}
		out = append(out, sf)
	}
	return out
}
