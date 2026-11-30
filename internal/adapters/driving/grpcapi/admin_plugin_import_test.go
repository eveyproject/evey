package grpcapi

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	"github.com/eveyproject/evey/internal/app/historyimport"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
)

// fakeHistoryImport answers with what the test sets.
type fakeHistoryImport struct {
	status    historyimport.Status
	err       error
	startedBy string
	mapping   []historyimport.MappingEntry
	preview   *historyimport.Preview
	applied   []string // preview id, then the excluded ids
	languages []string
	choices   []historyimport.UserChoice
	users     []historyimport.SourceUser
	discarded bool
	sources   []string // the source id of every call
}

func (f *fakeHistoryImport) ListSourceUsers(_ context.Context, _, src string) ([]historyimport.SourceUser, error) {
	f.sources = append(f.sources, src)
	if f.users != nil {
		return f.users, f.err
	}
	return []historyimport.SourceUser{{ID: "1", Name: "Owner"}}, f.err
}

func (f *fakeHistoryImport) Mapping(_ context.Context, _, src string) ([]historyimport.MappingEntry, error) {
	f.sources = append(f.sources, src)
	return f.mapping, f.err
}

func (f *fakeHistoryImport) SetMapping(_ context.Context, _, src string, e []historyimport.MappingEntry) ([]historyimport.MappingEntry, error) {
	f.sources = append(f.sources, src)
	if f.err != nil {
		return nil, f.err
	}
	f.mapping = e
	return e, nil
}

func (f *fakeHistoryImport) StartPreview(_ context.Context, _, src, by string) (historyimport.Status, error) {
	f.sources = append(f.sources, src)
	f.startedBy = by
	return f.status, f.err
}

func (f *fakeHistoryImport) GetPreview(_ context.Context, _, src string) (*historyimport.Preview, error) {
	f.sources = append(f.sources, src)
	return f.preview, f.err
}

func (f *fakeHistoryImport) ApplyChoices(_ context.Context, _, src, previewID string, excluded, languages []string, choices []historyimport.UserChoice, by string) (historyimport.Status, error) {
	f.sources = append(f.sources, src)
	if f.err != nil {
		return historyimport.Status{}, f.err
	}
	f.applied = append([]string{previewID}, excluded...)
	f.languages = languages
	f.choices = choices
	f.startedBy = by
	return f.status, nil
}

func (f *fakeHistoryImport) DiscardPreview(_ context.Context, _, src string) error {
	f.sources = append(f.sources, src)
	f.discarded = true
	return f.err
}

func (f *fakeHistoryImport) Status(_ context.Context, _, src string) (historyimport.Status, error) {
	f.sources = append(f.sources, src)
	return f.status, f.err
}

func TestHistoryImportHandlers(t *testing.T) {
	fake := &fakeHistoryImport{status: historyimport.Status{NeverRun: true}}
	h := &adminPluginHandler{translator: eveyi18n.NewEmpty(), enabled: true, historyImport: fake}
	ctx := adminCtx()

	st, err := h.GetHistoryImportStatus(ctx, &eveyv1.GetHistoryImportStatusRequest{PluginId: "p", SourceId: "src-1"})
	require.NoError(t, err)
	assert.True(t, st.NeverRun)
	assert.Nil(t, st.StartedAt)

	set, err := h.SetHistoryImportMapping(ctx, &eveyv1.SetHistoryImportMappingRequest{PluginId: "p", SourceId: "src-1", Entries: []*eveyv1.HistoryImportMappingEntry{
		{SourceUserId: "s", SourceUserName: "S", UserId: "u", ProfileId: "pr"},
	}})
	require.NoError(t, err)
	require.Len(t, set.Entries, 1)
	assert.Equal(t, "pr", set.Entries[0].ProfileId)

	at := time.Unix(1700000000, 0)
	fake.status = historyimport.Status{
		Running: true, CurrentSourceUser: "S",
		StartedAt: at, UsersTotal: 2, UsersDone: 1, Counts: historyimport.Counts{Received: 9, Imported: 5, Unmatched: 1, SkippedUser: 2, Ignored: 1},
		UnmatchedItems: []historyimport.UnmatchedItem{{Kind: "episode", Title: "T", Season: 1, Episode: 2}},
		SkippedUsers:   []historyimport.SkippedUser{{SourceUserID: "x", Records: 2}},
		Errors:         []string{"S: down"},
	}
	fake.status.Phase = historyimport.PhasePreviewing
	started, err := h.StartHistoryImportPreview(ctx, &eveyv1.StartHistoryImportPreviewRequest{PluginId: "p", SourceId: "src-1"})
	require.NoError(t, err)
	assert.NotEmpty(t, fake.startedBy)
	assert.True(t, started.Running)
	assert.Equal(t, int32(5), started.Imported)
	assert.Equal(t, int32(2), started.SkippedUser)
	assert.Equal(t, int64(1700000000), started.StartedAt.GetSeconds())
	assert.Nil(t, started.FinishedAt)
	require.Len(t, started.UnmatchedItems, 1)
	assert.Equal(t, int32(2), started.UnmatchedItems[0].Episode)
	assert.Equal(t, []string{"S: down"}, started.Errors)
	assert.Equal(t, historyimport.PhasePreviewing, started.Phase)
	assert.Nil(t, started.PreviewExpiresAt)

	empty, err := h.GetHistoryImportPreview(ctx, &eveyv1.GetHistoryImportPreviewRequest{PluginId: "p", SourceId: "src-1"})
	require.NoError(t, err)
	assert.False(t, empty.Ready)

	exp := at.Add(time.Hour)
	fake.preview = &historyimport.Preview{
		ID: "hip-1", CreatedAt: at, ExpiresAt: exp,
		Tally: historyimport.Tally{Changes: 2, PositionsReplaced: 1},
		Users: []historyimport.PreviewUser{{
			Entry:    historyimport.MappingEntry{SourceUserID: "s", SourceUserName: "S", UserID: "u", ProfileID: "pr"},
			UserName: "U", ProfileName: "P", Received: 3, Matched: 2,
			Tally: historyimport.Tally{NewlyWatched: 1, PositionsReplaced: 1, PositionsKept: 1, Changes: 2},
			Items: []historyimport.PreviewItem{{
				MediaItemID: "e1", Kind: "episode", Title: "Pilot", SeriesTitle: "Show", Season: 1, Episode: 1,
				Change: historyimport.ChangePositionReplaced,
				Evey:   historyimport.WatchState{Exists: true, PositionMs: 10, LastPlayedAt: at},
				Final:  historyimport.WatchState{Exists: true, PositionMs: 20, LastPlayedAt: exp},
			}},
			ItemsTruncated:     true,
			SourceLanguages:    historyimport.Languages{Audio: "fr", Subtitle: "en"},
			SourceSubtitleMode: "Always",
			ProfileLanguages:   historyimport.Languages{Audio: "de"},
			LanguagesChange:    true,
			Extras: historyimport.UserExtras{
				FavoritesNew: 3, RatingsKept: 1,
				Playlists:        []historyimport.PreviewPlaylist{{Name: "Soirée", Exists: true, ItemsTotal: 5, ItemsMatched: 4, ItemsNew: 2}},
				AvatarAvailable:  true,
				SourceParental:   historyimport.Parental{HasLimit: true, MaxAge: 12, Tags: []string{"horror"}},
				ParentalChange:   true,
				SourceLibraries:  historyimport.SourceLibraries{Known: true, Names: []string{"Films"}, Unresolved: []string{"Music"}},
				UserAllLibraries: true, LibraryAccessChange: true,
			},
		}},
	}
	pv, err := h.GetHistoryImportPreview(ctx, &eveyv1.GetHistoryImportPreviewRequest{PluginId: "p", SourceId: "src-1"})
	require.NoError(t, err)
	assert.True(t, pv.Ready)
	assert.Equal(t, "hip-1", pv.PreviewId)
	assert.Equal(t, exp.Unix(), pv.ExpiresAt.GetSeconds())
	assert.Equal(t, int32(1), pv.PositionsReplaced)
	require.Len(t, pv.Users, 1)
	pu := pv.Users[0]
	assert.Equal(t, "P", pu.ProfileName)
	assert.Equal(t, int32(1), pu.PositionsKept)
	assert.True(t, pu.ItemsTruncated)
	require.Len(t, pu.Items, 1)
	assert.Equal(t, "Show", pu.Items[0].SeriesTitle)
	assert.Equal(t, "position_replaced", pu.Items[0].Change)
	assert.Equal(t, int64(10), pu.Items[0].EveyPositionMs)
	assert.Equal(t, int64(20), pu.Items[0].FinalPositionMs)
	assert.True(t, pu.Items[0].EveyExists)
	assert.Equal(t, "fr", pu.SourceAudioLanguage)
	assert.Equal(t, "en", pu.SourceSubtitleLanguage)
	assert.Equal(t, "Always", pu.SourceSubtitleMode)
	assert.Equal(t, "de", pu.ProfileAudioLanguage)
	assert.Empty(t, pu.ProfileSubtitleLanguage)
	assert.True(t, pu.LanguagesChange)
	assert.Equal(t, int32(3), pu.FavoritesNew)
	assert.Equal(t, int32(1), pu.RatingsKept)
	require.Len(t, pu.Playlists, 1)
	assert.Equal(t, &eveyv1.HistoryImportPreviewPlaylist{Name: "Soirée", Exists: true, ItemsTotal: 5, ItemsMatched: 4, ItemsNew: 2}, pu.Playlists[0])
	assert.True(t, pu.AvatarAvailable)
	assert.True(t, pu.SourceHasParentalLimit)
	assert.Equal(t, int32(12), pu.SourceParentalMaxAge)
	assert.Equal(t, []string{"horror"}, pu.SourceBlockedTags)
	assert.True(t, pu.ParentalChange)
	assert.Equal(t, []string{"Films"}, pu.SourceLibraries)
	assert.Equal(t, []string{"Music"}, pu.UnresolvedLibraries)
	assert.True(t, pu.UserAllLibraries)
	assert.True(t, pu.LibraryAccessChange)

	fake.status = historyimport.Status{Phase: historyimport.PhaseApplied, PreviewID: ""}
	applied, err := h.ApplyHistoryImport(ctx, &eveyv1.ApplyHistoryImportRequest{PluginId: "p", SourceId: "src-1", PreviewId: "hip-1", ExcludedSourceUserIds: []string{"x"}, LanguageSourceUserIds: []string{"s"},
		Choices: []*eveyv1.HistoryImportUserChoice{{SourceUserId: "s", Favorites: true, Playlists: true, LibraryAccess: true}}})
	require.NoError(t, err)
	assert.Equal(t, "applied", applied.Phase)
	assert.Equal(t, []string{"hip-1", "x"}, fake.applied)
	assert.Equal(t, []string{"s"}, fake.languages)
	assert.Equal(t, []historyimport.UserChoice{{SourceUserID: "s", Favorites: true, Playlists: true, LibraryAccess: true}}, fake.choices)
	_, err = h.DiscardHistoryImportPreview(ctx, &eveyv1.DiscardHistoryImportPreviewRequest{PluginId: "p", SourceId: "src-1"})
	require.NoError(t, err)
	assert.True(t, fake.discarded)
}

func TestApplyHistoryImport_RefusalsCarryAStableReason(t *testing.T) {
	fake := &fakeHistoryImport{}
	h := &adminPluginHandler{translator: eveyi18n.NewEmpty(), enabled: true, historyImport: fake}
	ctx := adminCtx()
	for err, reason := range map[error]string{
		historyimport.ErrPreviewMissing: "preview_missing",
		historyimport.ErrPreviewExpired: "preview_expired",
		historyimport.ErrPreviewStale:   "preview_stale",
		historyimport.ErrMappingChanged: "mapping_changed",
	} {
		fake.err = err
		_, got := h.ApplyHistoryImport(ctx, &eveyv1.ApplyHistoryImportRequest{PluginId: "p", SourceId: "src-1", PreviewId: "hip-1"})
		st := status.Convert(got)
		assert.Equal(t, codes.FailedPrecondition, st.Code(), reason)
		var info *errdetails.ErrorInfo
		for _, d := range st.Details() {
			if i, ok := d.(*errdetails.ErrorInfo); ok {
				info = i
			}
		}
		require.NotNil(t, info, reason)
		assert.Equal(t, reason, info.Reason)
	}
}

func TestHistoryImportHandlers_Refusals(t *testing.T) {
	fake := &fakeHistoryImport{}
	h := &adminPluginHandler{translator: eveyi18n.NewEmpty(), enabled: true, historyImport: fake}
	ctx := adminCtx()
	cases := []struct {
		err  error
		code codes.Code
	}{
		{historyimport.ErrPluginNotFound, codes.NotFound},
		{historyimport.ErrNotImportPlugin, codes.FailedPrecondition},
		{historyimport.ErrPluginNotRunning, codes.FailedPrecondition},
		{historyimport.ErrImportRunning, codes.FailedPrecondition},
		{historyimport.ErrEmptyMapping, codes.FailedPrecondition},
		{&historyimport.PluginError{Message: "503"}, codes.FailedPrecondition},
		{&historyimport.MappingError{Reason: historyimport.MappingDuplicate, Value: "s"}, codes.InvalidArgument},
		{&historyimport.MappingError{Reason: historyimport.MappingProfileMismatch, Value: "pr"}, codes.InvalidArgument},
		{&historyimport.LanguagesError{SourceUserID: "s"}, codes.InvalidArgument},
		{&historyimport.ChoiceError{SourceUserID: "s", Category: historyimport.CategoryAvatar}, codes.InvalidArgument},
	}
	for _, tc := range cases {
		fake.err = tc.err
		_, err := h.StartHistoryImportPreview(ctx, &eveyv1.StartHistoryImportPreviewRequest{PluginId: "p", SourceId: "src-1"})
		assert.Equal(t, tc.code, status.Code(err), tc.err.Error())
	}

	fake.err = nil
	_, err := h.StartHistoryImportPreview(ctx, &eveyv1.StartHistoryImportPreviewRequest{})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	h.enabled = false
	_, err = h.StartHistoryImportPreview(ctx, &eveyv1.StartHistoryImportPreviewRequest{PluginId: "p", SourceId: "src-1"})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	_, err = h.ApplyHistoryImport(ctx, &eveyv1.ApplyHistoryImportRequest{PluginId: "p", SourceId: "src-1", PreviewId: "x"})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err), "applying is refused with the plugin system off")
	_, err = h.GetHistoryImportPreview(ctx, &eveyv1.GetHistoryImportPreviewRequest{PluginId: "p", SourceId: "src-1"})
	require.NoError(t, err, "reading the preview stays open")
	_, err = h.GetHistoryImportMapping(ctx, &eveyv1.GetHistoryImportMappingRequest{PluginId: "p", SourceId: "src-1"})
	require.NoError(t, err, "reading stays open with the plugin system off")
	_, err = h.GetHistoryImportStatus(context.Background(), &eveyv1.GetHistoryImportStatusRequest{PluginId: "p", SourceId: "src-1"})
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
	h.historyImport = nil
	h.enabled = true
	_, err = h.GetHistoryImportStatus(ctx, &eveyv1.GetHistoryImportStatusRequest{PluginId: "p", SourceId: "src-1"})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
}

func TestListHistoryImportSourceUsers_CarriesPictureLanguagesAndSuggestion(t *testing.T) {
	fake := &fakeHistoryImport{users: []historyimport.SourceUser{{
		ID: "1", Name: "Alice", AvatarDataURL: "data:image/png;base64,AAAA",
		AudioLanguage: "fr", SubtitleLanguage: "en", SubtitleMode: "Always",
		SuggestedUserID: "u1", SuggestedProfileID: "p1",
		Parental:  historyimport.Parental{HasLimit: true, MaxAge: 16, Tags: []string{"gore"}},
		Libraries: historyimport.SourceLibraries{Known: true, Names: []string{"Films"}, Unresolved: []string{"Docs"}},
	}}}
	h := &adminPluginHandler{translator: eveyi18n.NewEmpty(), enabled: true, historyImport: fake}
	resp, err := h.ListHistoryImportSourceUsers(adminCtx(), &eveyv1.ListHistoryImportSourceUsersRequest{PluginId: "p", SourceId: "src-1"})
	require.NoError(t, err)
	require.Len(t, resp.Users, 1)
	u := resp.Users[0]
	assert.Equal(t, "data:image/png;base64,AAAA", u.AvatarDataUrl)
	assert.Equal(t, "fr", u.AudioLanguage)
	assert.Equal(t, "en", u.SubtitleLanguage)
	assert.Equal(t, "Always", u.SubtitleMode)
	assert.Equal(t, "u1", u.SuggestedUserId)
	assert.Equal(t, "p1", u.SuggestedProfileId)
	assert.True(t, u.HasParentalLimit)
	assert.Equal(t, int32(16), u.ParentalMaxAge)
	assert.Equal(t, []string{"gore"}, u.BlockedTags)
	assert.False(t, u.AllLibraries)
	assert.Equal(t, []string{"Films"}, u.Libraries)
	assert.Equal(t, []string{"Docs"}, u.UnresolvedLibraries)
}

func TestHistoryStatusProto_CarriesWhatTheApplyWrote(t *testing.T) {
	at := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	st := historyimport.Status{Phase: historyimport.PhaseApplied,
		FinishedAt: at,
		Counts:     historyimport.Counts{Received: 10, Imported: 9, Unmatched: 1},
		Written:    7, AppliedBy: "usr-1", AppliedByName: "admin",
		AppliedUsers: []historyimport.AppliedUser{{
			SourceUserName: "Alice", UserName: "alice", ProfileName: "Main",
			NewlyWatched: 3, PositionsNew: 2, PositionsReplaced: 1, PlayCountsRaised: 4, LastPlayedUpdated: 5, UpToDate: 2,
			Languages: true, FavoritesAdded: 6, RatingsSet: 7, PlaylistsCreated: 1, PlaylistsCompleted: 2,
			Avatar: true, Parental: true, LibraryAccess: true,
		}},
	}
	out := historyStatusProto("plg", "src-1", st)
	assert.Equal(t, "admin", out.GetAppliedByName())
	assert.Equal(t, int32(7), out.GetWritten())
	assert.Equal(t, int32(9), out.GetImported(), "the existing counters stay")
	assert.Equal(t, at, out.GetFinishedAt().AsTime())
	require.Len(t, out.GetAppliedUsers(), 1)
	u := out.GetAppliedUsers()[0]
	assert.Equal(t, []string{"Alice", "alice", "Main"}, []string{u.GetSourceUserName(), u.GetUserName(), u.GetProfileName()})
	assert.Equal(t, []int32{3, 2, 1, 4, 5, 2, 6, 7, 1, 2}, []int32{
		u.GetNewlyWatched(), u.GetPositionsNew(), u.GetPositionsReplaced(), u.GetPlayCountsRaised(), u.GetLastPlayedUpdated(),
		u.GetUpToDate(), u.GetFavoritesAdded(), u.GetRatingsSet(), u.GetPlaylistsCreated(), u.GetPlaylistsCompleted(),
	})
	assert.Equal(t, []bool{true, true, true, true}, []bool{u.GetLanguages(), u.GetAvatar(), u.GetParental(), u.GetLibraryAccess()})

	old := historyStatusProto("plg", "src-1", historyimport.Status{Phase: historyimport.PhaseApplied, Counts: historyimport.Counts{Imported: 2}})
	assert.Empty(t, old.GetAppliedUsers(), "a report stored before these existed")
	assert.Zero(t, old.GetWritten())
}

func TestHistoryImport_EveryCallCarriesItsSource(t *testing.T) {
	fake := &fakeHistoryImport{status: historyimport.Status{NeverRun: true}}
	h := &adminPluginHandler{enabled: true, translator: eveyi18n.NewEmpty(), historyImport: fake}
	ctx := adminCtx()
	st, err := h.GetHistoryImportStatus(ctx, &eveyv1.GetHistoryImportStatusRequest{PluginId: "p", SourceId: "src-home"})
	require.NoError(t, err)
	assert.Equal(t, "src-home", st.GetSourceId())
	m, err := h.GetHistoryImportMapping(ctx, &eveyv1.GetHistoryImportMappingRequest{PluginId: "p", SourceId: "src-home"})
	require.NoError(t, err)
	assert.Equal(t, "src-home", m.GetSourceId())
	pv, err := h.GetHistoryImportPreview(ctx, &eveyv1.GetHistoryImportPreviewRequest{PluginId: "p", SourceId: "src-home"})
	require.NoError(t, err)
	assert.Equal(t, "src-home", pv.GetSourceId())
	_, err = h.ApplyHistoryImport(ctx, &eveyv1.ApplyHistoryImportRequest{PluginId: "p", SourceId: "src-home", PreviewId: "hip-1"})
	require.NoError(t, err)
	assert.Equal(t, []string{"src-home", "src-home", "src-home", "src-home"}, fake.sources)

	fake.err = historyimport.ErrSourceNotFound
	_, err = h.GetHistoryImportStatus(ctx, &eveyv1.GetHistoryImportStatusRequest{PluginId: "p", SourceId: "src-gone"})
	assert.Equal(t, codes.NotFound, status.Code(err))
	assert.Contains(t, status.Convert(err).Message(), "lan_source_not_found")
	fake.err = historyimport.ErrSourceRequired
	_, err = h.GetHistoryImportMapping(ctx, &eveyv1.GetHistoryImportMappingRequest{PluginId: "p"})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}
