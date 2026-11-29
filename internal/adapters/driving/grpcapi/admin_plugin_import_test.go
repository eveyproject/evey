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
	users     []historyimport.SourceUser
	discarded bool
}

func (f *fakeHistoryImport) ListSourceUsers(context.Context, string) ([]historyimport.SourceUser, error) {
	if f.users != nil {
		return f.users, f.err
	}
	return []historyimport.SourceUser{{ID: "1", Name: "Owner"}}, f.err
}

func (f *fakeHistoryImport) Mapping(context.Context, string) ([]historyimport.MappingEntry, error) {
	return f.mapping, f.err
}

func (f *fakeHistoryImport) SetMapping(_ context.Context, _ string, e []historyimport.MappingEntry) ([]historyimport.MappingEntry, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.mapping = e
	return e, nil
}

func (f *fakeHistoryImport) StartPreview(_ context.Context, _ string, by string) (historyimport.Status, error) {
	f.startedBy = by
	return f.status, f.err
}

func (f *fakeHistoryImport) GetPreview(context.Context, string) (*historyimport.Preview, error) {
	return f.preview, f.err
}

func (f *fakeHistoryImport) Apply(_ context.Context, _, previewID string, excluded, languages []string, by string) (historyimport.Status, error) {
	if f.err != nil {
		return historyimport.Status{}, f.err
	}
	f.applied = append([]string{previewID}, excluded...)
	f.languages = languages
	f.startedBy = by
	return f.status, nil
}

func (f *fakeHistoryImport) DiscardPreview(context.Context, string) error {
	f.discarded = true
	return f.err
}

func (f *fakeHistoryImport) Status(context.Context, string) (historyimport.Status, error) {
	return f.status, f.err
}

func TestHistoryImportHandlers(t *testing.T) {
	fake := &fakeHistoryImport{status: historyimport.Status{NeverRun: true}}
	h := &adminPluginHandler{translator: eveyi18n.NewEmpty(), enabled: true, historyImport: fake}
	ctx := adminCtx()

	st, err := h.GetHistoryImportStatus(ctx, &eveyv1.GetHistoryImportStatusRequest{PluginId: "p"})
	require.NoError(t, err)
	assert.True(t, st.NeverRun)
	assert.Nil(t, st.StartedAt)

	set, err := h.SetHistoryImportMapping(ctx, &eveyv1.SetHistoryImportMappingRequest{PluginId: "p", Entries: []*eveyv1.HistoryImportMappingEntry{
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
	started, err := h.StartHistoryImportPreview(ctx, &eveyv1.StartHistoryImportPreviewRequest{PluginId: "p"})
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

	empty, err := h.GetHistoryImportPreview(ctx, &eveyv1.GetHistoryImportPreviewRequest{PluginId: "p"})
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
		}},
	}
	pv, err := h.GetHistoryImportPreview(ctx, &eveyv1.GetHistoryImportPreviewRequest{PluginId: "p"})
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

	fake.status = historyimport.Status{Phase: historyimport.PhaseApplied, PreviewID: ""}
	applied, err := h.ApplyHistoryImport(ctx, &eveyv1.ApplyHistoryImportRequest{PluginId: "p", PreviewId: "hip-1", ExcludedSourceUserIds: []string{"x"}, LanguageSourceUserIds: []string{"s"}})
	require.NoError(t, err)
	assert.Equal(t, "applied", applied.Phase)
	assert.Equal(t, []string{"hip-1", "x"}, fake.applied)
	assert.Equal(t, []string{"s"}, fake.languages)
	_, err = h.DiscardHistoryImportPreview(ctx, &eveyv1.DiscardHistoryImportPreviewRequest{PluginId: "p"})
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
		_, got := h.ApplyHistoryImport(ctx, &eveyv1.ApplyHistoryImportRequest{PluginId: "p", PreviewId: "hip-1"})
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
	}
	for _, tc := range cases {
		fake.err = tc.err
		_, err := h.StartHistoryImportPreview(ctx, &eveyv1.StartHistoryImportPreviewRequest{PluginId: "p"})
		assert.Equal(t, tc.code, status.Code(err), tc.err.Error())
	}

	fake.err = nil
	_, err := h.StartHistoryImportPreview(ctx, &eveyv1.StartHistoryImportPreviewRequest{})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	h.enabled = false
	_, err = h.StartHistoryImportPreview(ctx, &eveyv1.StartHistoryImportPreviewRequest{PluginId: "p"})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	_, err = h.ApplyHistoryImport(ctx, &eveyv1.ApplyHistoryImportRequest{PluginId: "p", PreviewId: "x"})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err), "applying is refused with the plugin system off")
	_, err = h.GetHistoryImportPreview(ctx, &eveyv1.GetHistoryImportPreviewRequest{PluginId: "p"})
	require.NoError(t, err, "reading the preview stays open")
	_, err = h.GetHistoryImportMapping(ctx, &eveyv1.GetHistoryImportMappingRequest{PluginId: "p"})
	require.NoError(t, err, "reading stays open with the plugin system off")
	_, err = h.GetHistoryImportStatus(context.Background(), &eveyv1.GetHistoryImportStatusRequest{PluginId: "p"})
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
	h.historyImport = nil
	h.enabled = true
	_, err = h.GetHistoryImportStatus(ctx, &eveyv1.GetHistoryImportStatusRequest{PluginId: "p"})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
}

func TestListHistoryImportSourceUsers_CarriesPictureLanguagesAndSuggestion(t *testing.T) {
	fake := &fakeHistoryImport{users: []historyimport.SourceUser{{
		ID: "1", Name: "Alice", AvatarDataURL: "data:image/png;base64,AAAA",
		AudioLanguage: "fr", SubtitleLanguage: "en", SubtitleMode: "Always",
		SuggestedUserID: "u1", SuggestedProfileID: "p1",
	}}}
	h := &adminPluginHandler{translator: eveyi18n.NewEmpty(), enabled: true, historyImport: fake}
	resp, err := h.ListHistoryImportSourceUsers(adminCtx(), &eveyv1.ListHistoryImportSourceUsersRequest{PluginId: "p"})
	require.NoError(t, err)
	require.Len(t, resp.Users, 1)
	u := resp.Users[0]
	assert.Equal(t, "data:image/png;base64,AAAA", u.AvatarDataUrl)
	assert.Equal(t, "fr", u.AudioLanguage)
	assert.Equal(t, "en", u.SubtitleLanguage)
	assert.Equal(t, "Always", u.SubtitleMode)
	assert.Equal(t, "u1", u.SuggestedUserId)
	assert.Equal(t, "p1", u.SuggestedProfileId)
}
