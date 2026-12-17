package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"time"

	otelcodes "go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
	"github.com/eveyproject/evey/internal/pkg/sysinfo"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// registerDiagnosticRoute mounts GET /api/v1/admin/system/diagnostic, the JSON
// file an administrator attaches to a bug report. ?ffmpeg=true adds what ffmpeg
// wrote on the failures listed, which can name files.
func registerDiagnosticRoute(mux *http.ServeMux, tokenGen TokenVerifier, heavyRL *ratelimit.Limiter, src diagnosticSources) {
	admin := httpAdminMiddleware(tokenGen)
	mux.HandleFunc("GET /api/v1/admin/system/diagnostic", admin(ratelimit.MiddlewareFunc(heavyRL, func(w http.ResponseWriter, r *http.Request) {
		ctx, span := tracing.StartSpan(r.Context(), "http.admin.Diagnostic")
		defer span.End()
		report := src.build(ctx, r.URL.Query().Get("ffmpeg") == "true")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Disposition", `attachment; filename="`+diagnosticFilename(report)+`"`)
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			span.RecordError(err)
			span.SetStatus(otelcodes.Error, "json encode failed")
			slog.WarnContext(ctx, "diagnostic: encode failed", slog.Any("err", err))
		}
	})))
}

// diagnosticFilename is evey-diagnostic-<version>-<date>.json. The version can
// be a branch name: what does not belong in a file name becomes a hyphen.
func diagnosticFilename(r diagnosticReport) string {
	version := strings.Map(func(c rune) rune {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-', c == '_':
			return c
		}
		return '-'
	}, r.Server.Version)
	if version == "" {
		version = "unknown"
	}
	return "evey-diagnostic-" + version + "-" + r.GeneratedAt.Format(time.DateOnly) + ".json"
}

// diagnosticSources gathers what the report reads from the running server.
func (s *HTTPServer) diagnosticSources() diagnosticSources {
	src := diagnosticSources{
		server: func() diagServer {
			var uptime int64
			if !s.StartTime.IsZero() {
				uptime = int64(time.Since(s.StartTime).Seconds())
			}
			return diagServer{
				Version: s.Version, Commit: s.Commit, BuildDate: s.BuildDate, GoVersion: runtime.Version(),
				FFmpegVersion: sysinfo.FFmpegVersion(""), UptimeSeconds: uptime,
			}
		},
		host:        collectDiagHost,
		calibration: nil,
		media:       nil,
		classify:    s.FFmpegFailureClass,
		logDir:      s.LogDir,
		now:         time.Now,
	}
	// A nil *CalibrationService in the interface would not compare to nil.
	if s.CalibrationSvc != nil {
		src.calibration = s.CalibrationSvc
	}
	if s.LibQuerySvc != nil {
		src.media = diagMediaLookup(s.LibQuerySvc)
	}
	return src
}

func collectDiagHost() diagHost {
	mi := sysinfo.ReadMemInfo()
	return diagHost{
		OS: runtime.GOOS, Arch: runtime.GOARCH, CPUModel: sysinfo.CPUModel(),
		CPUs: runtime.NumCPU(), CPUBudget: sysinfo.CPUBudget(),
		MemoryBytes: mi.TotalBytes, MemoryBudgetBytes: mi.BudgetBytes, WSL: sysinfo.IsWSL(),
	}
}

// diagMediaReader is the slice of the library the report needs.
type diagMediaReader interface {
	GetMediaItem(ctx context.Context, id string) (*library.MediaItem, error)
	GetMediaStreams(ctx context.Context, mediaItemID string) ([]*library.MediaStream, error)
}

// diagMediaLookup describes a file by its container and its first picture and
// sound tracks. A title deleted since the error reads as unknown.
func diagMediaLookup(lib diagMediaReader) func(ctx context.Context, id string) *diagMedia {
	return func(ctx context.Context, id string) *diagMedia {
		item, err := lib.GetMediaItem(ctx, id)
		if err != nil || item == nil || item.File == nil {
			return nil
		}
		out := &diagMedia{Known: true, Container: diagMatch(diagContainerRe, strings.ToLower(item.File.ContainerFormat))}
		streams, err := lib.GetMediaStreams(ctx, id)
		if err != nil {
			return out
		}
		for _, st := range streams {
			switch {
			case st.StreamType == library.Video && out.VideoCodec == "":
				out.VideoCodec = diagMatch(diagRouteRe, strings.ToLower(st.Codec))
				if st.Width != nil {
					out.Width = *st.Width
				}
				if st.Height != nil {
					out.Height = *st.Height
				}
			case st.StreamType == library.Audio && out.AudioCodec == "":
				out.AudioCodec = diagMatch(diagRouteRe, strings.ToLower(st.Codec))
			}
		}
		return out
	}
}
