package grpcapi

import (
	"context"
	"errors"
	"os"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	applibrary "github.com/eveyproject/evey/internal/app/library"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	otelcodes "go.opentelemetry.io/otel/codes"
	"google.golang.org/grpc/codes"
)

// maxMergeIDLen bounds the two ids of a merge: a media id is a UUID.
const maxMergeIDLen = 64

// mergeIDs validates the two ids of a merge request.
func (d *adminMediaHandler) mergeIDs(ctx context.Context, req *eveyv1.MergeSeriesRequest) (string, string, error) {
	source, target := req.GetSourceId(), req.GetTargetId()
	if source == "" || target == "" || len(source) > maxMergeIDLen || len(target) > maxMergeIDLen {
		return "", "", d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.media.merge_ids_required")
	}
	return source, target, nil
}

func mergeSideProto(s applibrary.MergeSide) *eveyv1.SeriesMergeSide {
	return &eveyv1.SeriesMergeSide{Id: s.ID, Title: s.Title, Year: clampInt32(s.Year), Folder: s.Folder, Episodes: clampInt32(s.Episodes)}
}

func mergeMoveProto(m applibrary.MergeMove) *eveyv1.SeriesMergeMove {
	return &eveyv1.SeriesMergeMove{
		EpisodeId: m.EpisodeID, Season: clampInt32(m.Season), Episode: clampInt32(m.Episode),
		FromPath: m.From, ToPath: m.To, Size: m.Size, Companions: clampInt32(m.Companions), State: string(m.State),
	}
}

// PreviewMergeSeries says what MergeSeries would do; nothing changes.
func (d *adminMediaHandler) PreviewMergeSeries(ctx context.Context, req *eveyv1.MergeSeriesRequest) (*eveyv1.PreviewMergeSeriesResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.PreviewMergeSeries")
	defer span.End()
	if d.libCmd == nil {
		span.SetStatus(otelcodes.Error, "service not configured")
		return nil, d.translator.TranslatedError(ctx, codes.Unimplemented, "errors.admin.service_not_configured")
	}
	source, target, err := d.mergeIDs(ctx, req)
	if err != nil {
		return nil, err
	}
	plan, err := d.libCmd.PreviewMergeSeries(ctx, source, target)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, internalError(ctx, "preview merge series", err)
	}
	resp := &eveyv1.PreviewMergeSeriesResponse{
		State: string(plan.State), LibraryId: plan.LibraryID,
		Source: mergeSideProto(plan.Source), Target: mergeSideProto(plan.Target),
		Moves: make([]*eveyv1.SeriesMergeMove, 0, len(plan.Moves)),
	}
	for _, m := range plan.Moves {
		resp.Moves = append(resp.Moves, mergeMoveProto(m))
	}
	return resp, nil
}

// mergeRefusal maps the one refusal of a whole merge.
func (d *adminMediaHandler) mergeRefusal(ctx context.Context, err error) error {
	var refused *applibrary.MergeRefusedError
	switch {
	case errors.As(err, &refused):
		switch refused.State {
		case applibrary.MergeNotFound:
			return d.translator.TranslatedError(ctx, codes.NotFound, "errors.media.merge_not_found")
		case applibrary.MergeNotSeries:
			return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.media.merge_not_series")
		case applibrary.MergeSameEntry:
			return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.media.merge_same_entry")
		case applibrary.MergeDifferentLibrary:
			return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.media.merge_different_library")
		case applibrary.MergeDifferentSeries:
			return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.media.merge_different_series")
		case applibrary.MergeNoFolder:
			return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.media.merge_no_folder")
		case applibrary.MergeOK:
		}
	case errors.Is(err, applibrary.ErrScanInProgress):
		return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.library.scan_in_progress")
	}
	return internalError(ctx, "merge series", err)
}

// mergeFailureMessage words an episode that did not move, never with the raw
// error: only the one path the administrator must know of is named.
func (d *adminMediaHandler) mergeFailureMessage(ctx context.Context, err error) string {
	locale := eveyi18n.LocaleFromCtx(ctx)
	var stranded *applibrary.MergeStrandedError
	switch {
	case errors.As(err, &stranded):
		return d.translator.T(locale, "errors.media.merge_failed_stranded", map[string]string{"path": stranded.At})
	case errors.Is(err, applibrary.ErrMergeNotRefiled):
		return d.translator.T(locale, "errors.media.merge_failed_not_refiled")
	case errors.Is(err, applibrary.ErrMergeEntry):
		return d.translator.T(locale, "errors.media.merge_failed_entry")
	case errors.Is(err, applibrary.ErrMergeTaken):
		return d.translator.T(locale, "errors.media.merge_failed_taken")
	case errors.Is(err, os.ErrPermission):
		return d.translator.T(locale, "errors.media.merge_failed_permission")
	case errors.Is(err, os.ErrNotExist):
		return d.translator.T(locale, "errors.media.merge_failed_missing")
	}
	return d.translator.T(locale, "errors.media.merge_failed_move")
}

// MergeSeries merges the source entry into the target. What stayed behind
// comes back per episode; the call itself fails only when the two entries
// cannot be merged at all.
func (d *adminMediaHandler) MergeSeries(ctx context.Context, req *eveyv1.MergeSeriesRequest) (*eveyv1.MergeSeriesResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.MergeSeries")
	defer span.End()
	if d.libCmd == nil {
		span.SetStatus(otelcodes.Error, "service not configured")
		return nil, d.translator.TranslatedError(ctx, codes.Unimplemented, "errors.admin.service_not_configured")
	}
	source, target, err := d.mergeIDs(ctx, req)
	if err != nil {
		return nil, err
	}
	res, err := d.libCmd.MergeSeries(ctx, source, target)
	resp := &eveyv1.MergeSeriesResponse{SourceRemoved: res.SourceRemoved}
	audited := make([]map[string]any, 0, maxAuditedTrashEntries)
	for _, m := range res.Moved {
		resp.Moved = append(resp.Moved, mergeMoveProto(m))
		if len(audited) < maxAuditedTrashEntries {
			audited = append(audited, map[string]any{"id": m.EpisodeID, "from": m.From, "to": m.To})
		}
	}
	for _, m := range res.Skipped {
		resp.Skipped = append(resp.Skipped, mergeMoveProto(m))
	}
	for _, f := range res.Failed {
		resp.Failed = append(resp.Failed, &eveyv1.SeriesMergeFailure{EpisodeId: f.EpisodeID, FromPath: f.From, Message: d.mergeFailureMessage(ctx, f.Err)})
	}
	// One row for the merge, kept even if the page that asked is closed, and
	// written as soon as a file was touched: a merge cut short still moved
	// what it moved.
	if err == nil || len(res.Moved)+len(res.Failed) > 0 {
		d.audit(context.WithoutCancel(ctx), "merge_series", "media", target, map[string]any{
			"source_id": source, "moved": len(resp.Moved), "skipped": len(resp.Skipped), "failed": len(resp.Failed),
			"source_removed": res.SourceRemoved, "interrupted": err != nil, "moves": audited,
		})
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.mergeRefusal(ctx, err)
	}
	return resp, nil
}
