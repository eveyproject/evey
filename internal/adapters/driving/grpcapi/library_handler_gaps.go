package grpcapi

import (
	"context"
	"log/slog"
	"time"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	"github.com/eveyproject/evey/internal/adapters/driving/grpcapi/interceptors"
	appcatalog "github.com/eveyproject/evey/internal/app/catalog"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/pkg/auth"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// mayReadGaps: a plugin token carrying media.gaps (minted on an
// administrator's session alone), or an administrator's own session.
func mayReadGaps(ctx context.Context) bool {
	if pc := interceptors.PluginClaimsFromContext(ctx); pc != nil {
		return pc.HasScope(auth.MediaGapsScope)
	}
	c := interceptors.ClaimsFromContext(ctx)
	return c != nil && c.IsAdmin
}

func (h *libraryHandler) GetCatalogGaps(ctx context.Context, _ *eveyv1.GetCatalogGapsRequest) (*eveyv1.GetCatalogGapsResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.library.GetCatalogGaps")
	defer span.End()
	if h.catalog == nil {
		return nil, status.Error(codes.Unimplemented, "catalog gaps not configured")
	}
	if !mayReadGaps(ctx) {
		return nil, h.translator.TranslatedError(ctx, codes.PermissionDenied, "errors.auth.admin_access_required")
	}
	gaps, err := h.catalog.Gaps(ctx, nil)
	if err != nil {
		return nil, internalError(ctx, "catalog gaps", err)
	}
	out := catalogGapsToProto(gaps)
	h.markRequested(ctx, out)
	return out, nil
}

// Request statuses a saga film reports.
const (
	gapRequestNone     = "none"
	gapRequestPending  = "pending"
	gapRequestApproved = "approved"
)

// markRequested says, on each missing film, whether an open media request
// asks for it. Only the status: who asked stays out of what a plugin reads.
// A failed read leaves every film at none, the gaps themselves are whole.
func (h *libraryHandler) markRequested(ctx context.Context, out *eveyv1.GetCatalogGapsResponse) {
	var ids []int
	for _, sg := range out.Sagas {
		for _, p := range sg.Missing {
			p.RequestStatus = gapRequestNone
			if p.TmdbId > 0 {
				ids = append(ids, int(p.TmdbId))
			}
		}
	}
	if h.requests == nil || len(ids) == 0 {
		return
	}
	open, err := h.requests.OpenFilmRequests(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "catalog gaps: open requests not read", slog.Any("err", err))
		return
	}
	for _, sg := range out.Sagas {
		for _, p := range sg.Missing {
			switch open[int(p.TmdbId)] {
			case mediarequest.StatusApproved:
				p.RequestStatus = gapRequestApproved
			case mediarequest.StatusPending, mediarequest.StatusLater:
				p.RequestStatus = gapRequestPending
			}
		}
	}
}

func ymd(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.DateOnly)
}

func catalogGapsToProto(g appcatalog.Gaps) *eveyv1.GetCatalogGapsResponse {
	out := &eveyv1.GetCatalogGapsResponse{}
	for _, s := range g.Series {
		ps := &eveyv1.SeriesGaps{SeriesId: s.SeriesID, Title: s.Title, Year: int32(s.Year), FromCatalog: s.FromCatalog, TmdbId: int32(s.TmdbID), ImdbId: s.ImdbID}
		for _, se := range s.Seasons {
			ms := &eveyv1.MissingSeason{Season: int32(se.Season), Whole: se.Whole}
			for _, e := range se.Episodes {
				ms.Episodes = append(ms.Episodes, &eveyv1.MissingEpisode{Episode: int32(e.Episode), Title: e.Title, AirDate: ymd(e.AirDate)})
			}
			ps.Seasons = append(ps.Seasons, ms)
		}
		out.Series = append(out.Series, ps)
	}
	for _, sg := range g.Sagas {
		pg := &eveyv1.SagaGaps{CollectionId: sg.CollectionID, Name: sg.Name, Owned: int32(sg.Owned), TmdbId: int32(sg.TmdbID), PosterItemId: sg.PosterItemID}
		for _, p := range sg.Missing {
			pg.Missing = append(pg.Missing, &eveyv1.SagaPart{Title: p.Title, ReleaseDate: ymd(p.ReleaseDate), PosterUrl: p.PosterURL, TmdbId: int32(p.TmdbID)})
		}
		out.Sagas = append(out.Sagas, pg)
	}
	return out
}
