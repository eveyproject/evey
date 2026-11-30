package historyimport

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApply_ReportKeepsWhatEachUserGot(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		h.movieAt("10"+n, "m"+n)
	}
	old, recent := testNow.Add(-30*24*time.Hour), testNow.Add(-time.Hour)
	h.states.set("p1", "m2", WatchState{PositionMs: 50 * 60_000, LastPlayedAt: recent})       // newer here
	h.states.set("p1", "m3", WatchState{PositionMs: 10 * 60_000, LastPlayedAt: old})          // older here
	h.states.set("p1", "m4", WatchState{Completed: true, PlayCount: 2, LastPlayedAt: recent}) // watched here

	pv := h.preview(t, []MappingEntry{alice, bob},
		movieFor(alice, "101", true, 0, 2, old),
		movieFor(alice, "102", false, 20*60_000, 0, old),
		movieFor(alice, "103", false, 30*60_000, 0, recent),
		movieFor(alice, "104", true, 0, 1, old),
		movieFor(bob, "105", false, 20*60_000, 0, old),
	)
	st, err := h.svc.Apply(ctx, testPlugin, testSource, pv.ID, nil, nil, "u2")
	require.NoError(t, err)

	rep := waitReport(t, h.store)
	assert.Equal(t, []AppliedUser{
		{SourceUserName: "Alice", UserName: "u1", ProfileName: "Profile p1", NewlyWatched: 1, PositionsReplaced: 1, UpToDate: 2},
		{SourceUserName: "Bob", UserName: "u2", ProfileName: "Profile p2", PositionsNew: 1},
	}, rep.AppliedUsers)
	assert.Equal(t, 3, rep.Written, "the rows actually written, not the records matched")
	assert.Equal(t, 5, rep.Counts.Imported)
	assert.Equal(t, "u2", rep.AppliedBy)
	assert.Equal(t, "u2", rep.AppliedByName, "the applier's user name")
	assert.Equal(t, rep.AppliedUsers, st.AppliedUsers, "the apply answers the stored report")

	again, err := h.svc.Status(ctx, testPlugin, testSource)
	require.NoError(t, err)
	assert.Equal(t, rep.AppliedUsers, again.AppliedUsers)
	assert.Equal(t, 3, again.Written)
}

func TestApply_ReportExcludedUserIsNotListedAndAnUnknownApplierHasNoName(t *testing.T) {
	h := newHarness(t)
	h.movieAt("101", "m1")
	pv := h.preview(t, []MappingEntry{alice, bob},
		movieFor(alice, "101", true, 0, 1, testNow.Add(-time.Hour)),
		movieFor(bob, "101", true, 0, 1, testNow.Add(-time.Hour)),
	)
	_, err := h.svc.Apply(context.Background(), testPlugin, testSource, pv.ID, []string{bob.SourceUserID}, nil, "gone")
	require.NoError(t, err)
	rep := waitReport(t, h.store)
	require.Len(t, rep.AppliedUsers, 1)
	assert.Equal(t, "Alice", rep.AppliedUsers[0].SourceUserName)
	assert.Equal(t, "gone", rep.AppliedBy)
	assert.Empty(t, rep.AppliedByName)
}

func TestApply_ReportCountsTheOptInWrites(t *testing.T) {
	h := newHarness(t)
	x, _ := h.withExtras()
	for _, n := range []string{"1", "2", "3", "4"} {
		h.movieAt("10"+n, "m"+n)
	}
	k := func(item string) StateKey { return StateKey{ProfileID: "p1", MediaItemID: item} }
	x.favs[k("m2")] = true
	x.ratings[k("m3")] = -1
	x.playlists["p1"] = []PlaylistState{{ID: "pl-1", Name: "Sunday", Manual: true, Items: []string{"m2"}}}
	item := func(tmdb string) Record { return Record{Kind: KindMovie, IDs: map[string]string{"tmdb": tmdb}} }
	pv := h.previewWith(t, []MappingEntry{alice},
		[]Record{markRec(alice, "101", true, 1), markRec(alice, "102", true, 0), markRec(alice, "103", false, 1), markRec(alice, "104", true, 1)},
		[]Playlist{
			{SourceUserID: alice.SourceUserID, ID: "a", Name: "Night", Items: []Record{item("101")}},
			{SourceUserID: alice.SourceUserID, ID: "b", Name: "sunday", Items: []Record{item("101"), item("102")}},
		})
	_, err := h.svc.ApplyChoices(context.Background(), testPlugin, testSource, pv.ID, nil, nil,
		[]UserChoice{{SourceUserID: alice.SourceUserID, Favorites: true, Ratings: true, Playlists: true}}, "u1")
	require.NoError(t, err)
	rep := waitReport(t, h.store)
	require.Len(t, rep.AppliedUsers, 1)
	got := rep.AppliedUsers[0]
	assert.Equal(t, 2, got.FavoritesAdded, "m1 and m4, m2 was already a favorite")
	assert.Equal(t, 2, got.RatingsSet, "m1 and m4, m3 keeps its opinion")
	assert.Equal(t, 1, got.PlaylistsCreated)
	assert.Equal(t, 1, got.PlaylistsCompleted)
	assert.False(t, got.Avatar)
	assert.False(t, got.Parental)
	assert.False(t, got.LibraryAccess)
	assert.False(t, got.Languages)
	assert.Zero(t, rep.Written, "marks are not watch states")
}

func TestReport_AnOldStoredReportStillReads(t *testing.T) {
	old := `{"users_total":2,"users_done":2,"counts":{"received":10,"imported":8,"unmatched":2,"skipped_user":0,"ignored":0},` +
		`"unmatched_items":[{"source_user_name":"Alice","kind":"movie","title":"Lost","year":1999}],"skipped_users":null,"errors":null}`
	var rep Report
	require.NoError(t, json.Unmarshal([]byte(old), &rep))
	assert.Equal(t, 8, rep.Counts.Imported)
	assert.Len(t, rep.UnmatchedItems, 1)
	assert.Empty(t, rep.AppliedUsers)
	assert.Zero(t, rep.Written)
	assert.Empty(t, rep.AppliedByName)

	// A report without them stores none of the new keys.
	out, err := json.Marshal(rep)
	require.NoError(t, err)
	for _, key := range []string{"applied_users", "written", "applied_by", "applied_by_name"} {
		assert.NotContains(t, string(out), `"`+key+`"`)
	}
}
