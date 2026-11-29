package grpcapi

import (
	"context"
	"errors"
	"strconv"

	otelcodes "go.opentelemetry.io/otel/codes"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	"github.com/eveyproject/evey/internal/app/historyimport"
	"github.com/eveyproject/evey/internal/domain/shared"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// pluginHistoryImport is the watch history import (*historyimport.Service).
type pluginHistoryImport interface {
	ListSourceUsers(ctx context.Context, pluginID, sourceID string) ([]historyimport.SourceUser, error)
	Mapping(ctx context.Context, pluginID, sourceID string) ([]historyimport.MappingEntry, error)
	SetMapping(ctx context.Context, pluginID, sourceID string, entries []historyimport.MappingEntry) ([]historyimport.MappingEntry, error)
	StartPreview(ctx context.Context, pluginID, sourceID, startedBy string) (historyimport.Status, error)
	GetPreview(ctx context.Context, pluginID, sourceID string) (*historyimport.Preview, error)
	ApplyChoices(ctx context.Context, pluginID, sourceID, previewID string, excluded, languages []string, choices []historyimport.UserChoice, appliedBy string) (historyimport.Status, error)
	DiscardPreview(ctx context.Context, pluginID, sourceID string) error
	Status(ctx context.Context, pluginID, sourceID string) (historyimport.Status, error)
}

// Reasons of the refused apply, in the ErrorInfo of a FailedPrecondition: the
// client matches on them and offers to simulate again.
const (
	HistoryPreviewMissing = "preview_missing"
	HistoryPreviewExpired = "preview_expired"
	HistoryPreviewStale   = "preview_stale"
	HistoryMappingChanged = "mapping_changed"
)

// historyImportOrNil keeps an absent service a true nil interface.
func historyImportOrNil(s *historyimport.Service) pluginHistoryImport {
	if s == nil {
		return nil
	}
	return s
}

// historyImportReady checks what every history import RPC needs.
func (d *adminPluginHandler) historyImportReady(ctx context.Context, pluginID string, mutating bool) error {
	if _, err := requireClaims(ctx); err != nil {
		return err
	}
	if mutating {
		if err := d.requireEnabled(ctx); err != nil {
			return err
		}
	}
	if d.historyImport == nil {
		return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.system_disabled")
	}
	if pluginID == "" {
		return d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.id_required")
	}
	return nil
}

func (d *adminPluginHandler) ListHistoryImportSourceUsers(ctx context.Context, req *eveyv1.ListHistoryImportSourceUsersRequest) (*eveyv1.ListHistoryImportSourceUsersResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.ListHistoryImportSourceUsers")
	defer span.End()
	// Mutating: it runs the plugin, which reaches out to its server.
	if err := d.historyImportReady(ctx, req.GetPluginId(), true); err != nil {
		return nil, err
	}
	users, err := d.historyImport.ListSourceUsers(ctx, req.GetPluginId(), req.GetSourceId())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.historyImportError(ctx, "list history import source users", err)
	}
	out := &eveyv1.ListHistoryImportSourceUsersResponse{Users: make([]*eveyv1.HistoryImportSourceUser, 0, len(users))}
	for _, u := range users {
		out.Users = append(out.Users, &eveyv1.HistoryImportSourceUser{
			Id: u.ID, Name: u.Name, AvatarDataUrl: u.AvatarDataURL,
			AudioLanguage: u.AudioLanguage, SubtitleLanguage: u.SubtitleLanguage, SubtitleMode: u.SubtitleMode,
			SuggestedUserId: string(u.SuggestedUserID), SuggestedProfileId: string(u.SuggestedProfileID),
			HasParentalLimit: u.Parental.HasLimit, ParentalMaxAge: int32(u.Parental.MaxAge),
			BlockedTags:  append([]string(nil), u.Parental.Tags...),
			AllLibraries: u.Libraries.All, Libraries: append([]string(nil), u.Libraries.Names...),
			UnresolvedLibraries: append([]string(nil), u.Libraries.Unresolved...),
		})
	}
	return out, nil
}

func (d *adminPluginHandler) GetHistoryImportMapping(ctx context.Context, req *eveyv1.GetHistoryImportMappingRequest) (*eveyv1.HistoryImportMapping, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.GetHistoryImportMapping")
	defer span.End()
	if err := d.historyImportReady(ctx, req.GetPluginId(), false); err != nil {
		return nil, err
	}
	entries, err := d.historyImport.Mapping(ctx, req.GetPluginId(), req.GetSourceId())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.historyImportError(ctx, "get history import mapping", err)
	}
	return historyMappingProto(req.GetPluginId(), req.GetSourceId(), entries), nil
}

func (d *adminPluginHandler) SetHistoryImportMapping(ctx context.Context, req *eveyv1.SetHistoryImportMappingRequest) (*eveyv1.HistoryImportMapping, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.SetHistoryImportMapping")
	defer span.End()
	if err := d.historyImportReady(ctx, req.GetPluginId(), true); err != nil {
		return nil, err
	}
	in := make([]historyimport.MappingEntry, 0, len(req.GetEntries()))
	for _, e := range req.GetEntries() {
		in = append(in, historyimport.MappingEntry{
			SourceUserID:   e.GetSourceUserId(),
			SourceUserName: e.GetSourceUserName(),
			UserID:         shared.UserID(e.GetUserId()),
			ProfileID:      shared.ProfileID(e.GetProfileId()),
		})
	}
	entries, err := d.historyImport.SetMapping(ctx, req.GetPluginId(), req.GetSourceId(), in)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.historyImportError(ctx, "set history import mapping", err)
	}
	return historyMappingProto(req.GetPluginId(), req.GetSourceId(), entries), nil
}

func (d *adminPluginHandler) StartHistoryImportPreview(ctx context.Context, req *eveyv1.StartHistoryImportPreviewRequest) (*eveyv1.HistoryImportStatus, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.StartHistoryImportPreview")
	defer span.End()
	if err := d.historyImportReady(ctx, req.GetPluginId(), true); err != nil {
		return nil, err
	}
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	st, err := d.historyImport.StartPreview(ctx, req.GetPluginId(), req.GetSourceId(), claims.UserID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.historyImportError(ctx, "start history import preview", err)
	}
	return historyStatusProto(req.GetPluginId(), req.GetSourceId(), st), nil
}

func (d *adminPluginHandler) GetHistoryImportPreview(ctx context.Context, req *eveyv1.GetHistoryImportPreviewRequest) (*eveyv1.HistoryImportPreview, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.GetHistoryImportPreview")
	defer span.End()
	if err := d.historyImportReady(ctx, req.GetPluginId(), false); err != nil {
		return nil, err
	}
	pv, err := d.historyImport.GetPreview(ctx, req.GetPluginId(), req.GetSourceId())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.historyImportError(ctx, "get history import preview", err)
	}
	return historyPreviewProto(req.GetPluginId(), req.GetSourceId(), pv), nil
}

func (d *adminPluginHandler) ApplyHistoryImport(ctx context.Context, req *eveyv1.ApplyHistoryImportRequest) (*eveyv1.HistoryImportStatus, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.ApplyHistoryImport")
	defer span.End()
	if err := d.historyImportReady(ctx, req.GetPluginId(), true); err != nil {
		return nil, err
	}
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	choices := make([]historyimport.UserChoice, 0, len(req.GetChoices()))
	for _, c := range req.GetChoices() {
		choices = append(choices, historyimport.UserChoice{
			SourceUserID: c.GetSourceUserId(), Favorites: c.GetFavorites(), Ratings: c.GetRatings(),
			Playlists: c.GetPlaylists(), Avatar: c.GetAvatar(), Parental: c.GetParental(), LibraryAccess: c.GetLibraryAccess(),
		})
	}
	st, err := d.historyImport.ApplyChoices(ctx, req.GetPluginId(), req.GetSourceId(), req.GetPreviewId(), req.GetExcludedSourceUserIds(), req.GetLanguageSourceUserIds(), choices, claims.UserID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.historyImportError(ctx, "apply history import", err)
	}
	return historyStatusProto(req.GetPluginId(), req.GetSourceId(), st), nil
}

func (d *adminPluginHandler) DiscardHistoryImportPreview(ctx context.Context, req *eveyv1.DiscardHistoryImportPreviewRequest) (*eveyv1.DiscardHistoryImportPreviewResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.DiscardHistoryImportPreview")
	defer span.End()
	if err := d.historyImportReady(ctx, req.GetPluginId(), true); err != nil {
		return nil, err
	}
	if err := d.historyImport.DiscardPreview(ctx, req.GetPluginId(), req.GetSourceId()); err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.historyImportError(ctx, "discard history import preview", err)
	}
	return &eveyv1.DiscardHistoryImportPreviewResponse{}, nil
}

func (d *adminPluginHandler) GetHistoryImportStatus(ctx context.Context, req *eveyv1.GetHistoryImportStatusRequest) (*eveyv1.HistoryImportStatus, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.GetHistoryImportStatus")
	defer span.End()
	if err := d.historyImportReady(ctx, req.GetPluginId(), false); err != nil {
		return nil, err
	}
	st, err := d.historyImport.Status(ctx, req.GetPluginId(), req.GetSourceId())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.historyImportError(ctx, "get history import status", err)
	}
	return historyStatusProto(req.GetPluginId(), req.GetSourceId(), st), nil
}

// historyImportError maps the import's refusals.
func (d *adminPluginHandler) historyImportError(ctx context.Context, op string, err error) error {
	var mapErr *historyimport.MappingError
	var plugErr *historyimport.PluginError
	var langErr *historyimport.LanguagesError
	var choiceErr *historyimport.ChoiceError
	switch {
	case errors.Is(err, historyimport.ErrPluginNotFound):
		return d.translator.TranslatedError(ctx, codes.NotFound, "errors.plugin.not_found")
	case errors.Is(err, historyimport.ErrSourceRequired):
		return d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.lan_source_required")
	case errors.Is(err, historyimport.ErrSourceNotFound):
		return d.translator.TranslatedError(ctx, codes.NotFound, "errors.plugin.lan_source_not_found")
	case errors.Is(err, historyimport.ErrNotImportPlugin):
		return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.history_not_importer")
	case errors.Is(err, historyimport.ErrPluginNotRunning):
		return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.history_plugin_not_running")
	case errors.Is(err, historyimport.ErrImportRunning):
		return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.history_import_running")
	case errors.Is(err, historyimport.ErrPreviewMissing):
		return d.historyApplyRefused(ctx, HistoryPreviewMissing, "errors.plugin.history_preview_missing")
	case errors.Is(err, historyimport.ErrPreviewExpired):
		return d.historyApplyRefused(ctx, HistoryPreviewExpired, "errors.plugin.history_preview_expired")
	case errors.Is(err, historyimport.ErrPreviewStale):
		return d.historyApplyRefused(ctx, HistoryPreviewStale, "errors.plugin.history_preview_stale")
	case errors.Is(err, historyimport.ErrMappingChanged):
		return d.historyApplyRefused(ctx, HistoryMappingChanged, "errors.plugin.history_mapping_changed")
	case errors.Is(err, historyimport.ErrEmptyMapping):
		return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.history_mapping_empty")
	case errors.As(err, &langErr):
		return d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.history_languages_refused", map[string]string{"id": langErr.SourceUserID})
	case errors.As(err, &choiceErr):
		return d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.history_choice_refused", map[string]string{"id": choiceErr.SourceUserID, "category": choiceErr.Category})
	case errors.As(err, &plugErr):
		return d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.history_source_failed", map[string]string{"reason": plugErr.Message})
	case errors.As(err, &mapErr):
		switch mapErr.Reason {
		case historyimport.MappingTooLarge:
			return d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.history_mapping_too_large", map[string]string{"max": strconv.Itoa(historyimport.MaxMappingEntries)})
		case historyimport.MappingSourceRequired:
			return d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.history_mapping_source_required")
		case historyimport.MappingDuplicate:
			return d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.history_mapping_duplicate", map[string]string{"id": mapErr.Value})
		case historyimport.MappingUserNotFound:
			return d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.history_mapping_user_not_found", map[string]string{"id": mapErr.Value})
		case historyimport.MappingProfileMismatch:
			return d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.history_mapping_profile_mismatch", map[string]string{"id": mapErr.Value})
		}
	}
	return internalError(ctx, op, err)
}

// historyApplyRefused is a FailedPrecondition with a translated message and
// an ErrorInfo carrying the stable reason.
func (d *adminPluginHandler) historyApplyRefused(ctx context.Context, reason, key string) error {
	msg := key
	if d.translator != nil {
		msg = d.translator.T(eveyi18n.LocaleFromCtx(ctx), key)
	}
	st, err := status.New(codes.FailedPrecondition, msg).WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: "evey"})
	if err != nil {
		return status.Error(codes.FailedPrecondition, msg)
	}
	return st.Err()
}

func historyMappingProto(pluginID, sourceID string, entries []historyimport.MappingEntry) *eveyv1.HistoryImportMapping {
	out := &eveyv1.HistoryImportMapping{PluginId: pluginID, SourceId: sourceID, Entries: make([]*eveyv1.HistoryImportMappingEntry, 0, len(entries))}
	for _, e := range entries {
		out.Entries = append(out.Entries, &eveyv1.HistoryImportMappingEntry{
			SourceUserId:   e.SourceUserID,
			SourceUserName: e.SourceUserName,
			UserId:         string(e.UserID),
			ProfileId:      string(e.ProfileID),
		})
	}
	return out
}

func historyStatusProto(pluginID, sourceID string, st historyimport.Status) *eveyv1.HistoryImportStatus {
	if st.NeverRun {
		return &eveyv1.HistoryImportStatus{PluginId: pluginID, SourceId: sourceID, NeverRun: true, Phase: historyimport.PhaseIdle}
	}
	out := &eveyv1.HistoryImportStatus{
		PluginId:          pluginID,
		SourceId:          sourceID,
		Running:           st.Running,
		UsersTotal:        int32(st.UsersTotal),
		UsersDone:         int32(st.UsersDone),
		CurrentSourceUser: st.CurrentSourceUser,
		Received:          int32(st.Counts.Received),
		Imported:          int32(st.Counts.Imported),
		Unmatched:         int32(st.Counts.Unmatched),
		SkippedUser:       int32(st.Counts.SkippedUser),
		Ignored:           int32(st.Counts.Ignored),
		Errors:            append([]string(nil), st.Errors...),
		Phase:             st.Phase,
		PreviewId:         st.PreviewID,
		AppliedByName:     st.AppliedByName,
		Written:           int32(st.Written),
	}
	for _, u := range st.AppliedUsers {
		out.AppliedUsers = append(out.AppliedUsers, &eveyv1.HistoryImportAppliedUser{
			SourceUserName: u.SourceUserName, UserName: u.UserName, ProfileName: u.ProfileName,
			NewlyWatched: int32(u.NewlyWatched), PositionsNew: int32(u.PositionsNew),
			PositionsReplaced: int32(u.PositionsReplaced), PlayCountsRaised: int32(u.PlayCountsRaised),
			LastPlayedUpdated: int32(u.LastPlayedUpdated), UpToDate: int32(u.UpToDate),
			Languages: u.Languages, FavoritesAdded: int32(u.FavoritesAdded), RatingsSet: int32(u.RatingsSet),
			PlaylistsCreated: int32(u.PlaylistsCreated), PlaylistsCompleted: int32(u.PlaylistsCompleted),
			Avatar: u.Avatar, Parental: u.Parental, LibraryAccess: u.LibraryAccess,
		})
	}
	if !st.PreviewExpiresAt.IsZero() {
		out.PreviewExpiresAt = timestamppb.New(st.PreviewExpiresAt)
	}
	if !st.StartedAt.IsZero() {
		out.StartedAt = timestamppb.New(st.StartedAt)
	}
	if !st.FinishedAt.IsZero() {
		out.FinishedAt = timestamppb.New(st.FinishedAt)
	}
	for _, u := range st.UnmatchedItems {
		out.UnmatchedItems = append(out.UnmatchedItems, &eveyv1.HistoryImportUnmatched{
			SourceUserName: u.SourceUserName, Kind: u.Kind, Title: u.Title,
			Year: int32(u.Year), Season: int32(u.Season), Episode: int32(u.Episode),
		})
	}
	for _, u := range st.SkippedUsers {
		out.SkippedUsers = append(out.SkippedUsers, &eveyv1.HistoryImportSkippedUser{
			SourceUserId: u.SourceUserID, SourceUserName: u.SourceUserName, Records: int32(u.Records),
		})
	}
	return out
}

func historyPreviewProto(pluginID, sourceID string, pv *historyimport.Preview) *eveyv1.HistoryImportPreview {
	if pv == nil {
		return &eveyv1.HistoryImportPreview{PluginId: pluginID, SourceId: sourceID}
	}
	out := &eveyv1.HistoryImportPreview{
		PluginId:          pluginID,
		SourceId:          sourceID,
		Ready:             true,
		PreviewId:         pv.ID,
		CreatedAt:         timestamppb.New(pv.CreatedAt),
		ExpiresAt:         timestamppb.New(pv.ExpiresAt),
		Errors:            append([]string(nil), pv.Errors...),
		Changes:           int32(pv.Tally.Changes),
		PositionsReplaced: int32(pv.Tally.PositionsReplaced),
	}
	for _, u := range pv.SkippedUsers {
		out.SkippedUsers = append(out.SkippedUsers, &eveyv1.HistoryImportSkippedUser{
			SourceUserId: u.SourceUserID, SourceUserName: u.SourceUserName, Records: int32(u.Records),
		})
	}
	for _, u := range pv.Users {
		pu := &eveyv1.HistoryImportPreviewUser{
			SourceUserId:       u.Entry.SourceUserID,
			SourceUserName:     u.Entry.SourceUserName,
			UserId:             string(u.Entry.UserID),
			UserName:           u.UserName,
			ProfileId:          string(u.Entry.ProfileID),
			ProfileName:        u.ProfileName,
			Received:           int32(u.Received),
			Matched:            int32(u.Matched),
			Unmatched:          int32(u.Unmatched),
			Ignored:            int32(u.Ignored),
			NewlyWatched:       int32(u.Tally.NewlyWatched),
			AlreadyWatched:     int32(u.Tally.AlreadyWatched),
			PositionsNew:       int32(u.Tally.PositionsNew),
			PositionsReplaced:  int32(u.Tally.PositionsReplaced),
			PositionsKept:      int32(u.Tally.PositionsKept),
			PlayCountsRaised:   int32(u.Tally.PlayCountsRaised),
			Changes:            int32(u.Tally.Changes),
			ItemsTruncated:     u.ItemsTruncated,
			UnmatchedTruncated: u.UnmatchedTruncated,
			MatchedByFile:      int32(u.MatchedByFile),
			MatchedByIds:       int32(u.MatchedByIDs),
			MatchedByTitle:     int32(u.MatchedByTitle),
			DivergentIds:       int32(u.DivergentIDs),
			DivergentTruncated: u.DivergentTruncated,

			SourceAudioLanguage:     u.SourceLanguages.Audio,
			SourceSubtitleLanguage:  u.SourceLanguages.Subtitle,
			SourceSubtitleMode:      u.SourceSubtitleMode,
			ProfileAudioLanguage:    u.ProfileLanguages.Audio,
			ProfileSubtitleLanguage: u.ProfileLanguages.Subtitle,
			LanguagesChange:         u.LanguagesChange,
			LastPlayedUpdated:       int32(u.Tally.LastPlayedUpdated),
		}
		fillPreviewExtras(pu, u.Extras)
		for _, d := range u.DivergentItems {
			pu.DivergentItems = append(pu.DivergentItems, &eveyv1.HistoryImportDivergentItem{
				MediaItemId: d.MediaItemID, Kind: d.Kind, Title: d.Title, SeriesTitle: d.SeriesTitle,
				Season: int32(d.Season), Episode: int32(d.Episode), SourceTitle: d.SourceTitle,
				SourceIds: d.SourceIDs, EveyIds: d.EveyIDs,
			})
		}
		for _, it := range u.Items {
			pi := &eveyv1.HistoryImportPreviewItem{
				MediaItemId:     it.MediaItemID,
				Kind:            it.Kind,
				Title:           it.Title,
				SeriesTitle:     it.SeriesTitle,
				Season:          int32(it.Season),
				Episode:         int32(it.Episode),
				Change:          it.Change,
				EveyExists:      it.Evey.Exists,
				EveyCompleted:   it.Evey.Completed,
				EveyPositionMs:  it.Evey.PositionMs,
				EveyPlayCount:   int32(it.Evey.PlayCount),
				FinalCompleted:  it.Final.Completed,
				FinalPositionMs: it.Final.PositionMs,
				FinalPlayCount:  int32(it.Final.PlayCount),
			}
			if it.Evey.Exists {
				pi.EveyLastPlayedAt = timestamppb.New(it.Evey.LastPlayedAt)
			}
			pi.FinalLastPlayedAt = timestamppb.New(it.Final.LastPlayedAt)
			pu.Items = append(pu.Items, pi)
		}
		for _, it := range u.UnmatchedItems {
			pu.UnmatchedItems = append(pu.UnmatchedItems, &eveyv1.HistoryImportUnmatched{
				SourceUserName: it.SourceUserName, Kind: it.Kind, Title: it.Title,
				Year: int32(it.Year), Season: int32(it.Season), Episode: int32(it.Episode),
			})
		}
		out.Users = append(out.Users, pu)
	}
	return out
}

// fillPreviewExtras sets the opt-in categories of a preview user.
func fillPreviewExtras(pu *eveyv1.HistoryImportPreviewUser, x historyimport.UserExtras) {
	pu.FavoritesNew, pu.FavoritesPresent = int32(x.FavoritesNew), int32(x.FavoritesPresent)
	pu.RatingsNew, pu.RatingsPresent, pu.RatingsKept = int32(x.RatingsNew), int32(x.RatingsPresent), int32(x.RatingsKept)
	for _, p := range x.Playlists {
		pu.Playlists = append(pu.Playlists, &eveyv1.HistoryImportPreviewPlaylist{
			Name: p.Name, Exists: p.Exists, ItemsTotal: int32(p.ItemsTotal),
			ItemsMatched: int32(p.ItemsMatched), ItemsNew: int32(p.ItemsNew),
		})
	}
	pu.AvatarAvailable, pu.ProfileHasAvatar = x.AvatarAvailable, x.ProfileHasAvatar
	pu.SourceHasParentalLimit = x.SourceParental.HasLimit
	pu.SourceParentalMaxAge = int32(x.SourceParental.MaxAge)
	pu.SourceBlockedTags = append([]string(nil), x.SourceParental.Tags...)
	pu.ProfileHasParentalLimit = x.ProfileParental.HasLimit
	pu.ProfileParentalMaxAge = int32(x.ProfileParental.MaxAge)
	pu.ProfileBlockedTags = append([]string(nil), x.ProfileParental.Tags...)
	pu.ProfileParentalEffective, pu.ParentalChange = x.ProfileParentalEffective, x.ParentalChange
	pu.SourceAllLibraries = x.SourceLibraries.All
	pu.SourceLibraries = append([]string(nil), x.SourceLibraries.Names...)
	pu.UnresolvedLibraries = append([]string(nil), x.SourceLibraries.Unresolved...)
	pu.UserAllLibraries = x.UserAllLibraries
	pu.UserLibraries = append([]string(nil), x.UserLibraries...)
	pu.LibraryAccessChange = x.LibraryAccessChange
}
