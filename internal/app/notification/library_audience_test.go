package notification_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appnotification "github.com/eveyproject/evey/internal/app/notification"
	libevent "github.com/eveyproject/evey/internal/domain/library"
	notiffakes "github.com/eveyproject/evey/internal/domain/notification/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/eveyproject/evey/internal/domain/user"
	userfakes "github.com/eveyproject/evey/internal/domain/user/fakes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubAudience struct {
	byLibrary map[shared.LibraryID]map[shared.UserID]bool
	err       error
}

func (a stubAudience) UsersWithAccess(_ context.Context, id shared.LibraryID) (map[shared.UserID]bool, error) {
	return a.byLibrary[id], a.err
}

// Every shape the fan-out knows (a film, a series batch, a lone season, lone
// episodes, an album, loose tracks) must stay with the users who may see the
// library: the row, the push and the e-mail all start from it.
func TestMediaItemAdded_StaysWithTheLibrarysAudience(t *testing.T) {
	t.Parallel()
	for name, events := range map[string][]libevent.MediaItemAdded{
		"movie":            {{MediaItemID: "m1", Title: "Film", Type: libevent.MediaItemType(libevent.Movie)}},
		"series":           {{MediaItemID: "s1", Title: "Show", Type: libevent.Series}},
		"season":           {{MediaItemID: "sa1", Title: "Season 1", SeriesTitle: "Show", Type: libevent.Season}},
		"season, episodes": {{MediaItemID: "sa1", Title: "Season 1", SeriesTitle: "Show", Type: libevent.Season}, {MediaItemID: "e1", Title: "One", SeriesTitle: "Show", Type: libevent.Episode}},
		"episode":          {{MediaItemID: "e1", Title: "One", SeriesTitle: "Show", Type: libevent.Episode}},
		"episodes":         {{MediaItemID: "e1", Title: "One", SeriesTitle: "Show", Type: libevent.Episode}, {MediaItemID: "e2", Title: "Two", SeriesTitle: "Show", Type: libevent.Episode}},
		"album":            {{MediaItemID: "a1", Title: "Record", Type: libevent.Album}},
		"tracks":           {{MediaItemID: "t1", Title: "Song", SeriesTitle: "Record", Type: libevent.Track}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			repo := notiffakes.NewFakeNotificationRepository()
			profiles := userfakes.NewFakeProfileRepository()
			require.NoError(t, profiles.Create(ctx, &user.Profile{ID: "p1", UserID: "u1", Name: "In"}))
			require.NoError(t, profiles.Create(ctx, &user.Profile{ID: "p2", UserID: "u2", Name: "Out"}))
			bus := sharedfakes.NewFakeEventBus()
			svc := appnotification.NewCommandService(repo, notiffakes.NewFakeSettingsRepository(), notiffakes.NewFakeWatchHistoryAnalyzer(), profiles, bus,
				appnotification.WithBatchDelay(time.Hour),
				appnotification.WithLibraryAudience(stubAudience{byLibrary: map[shared.LibraryID]map[shared.UserID]bool{"lib1": {"u1": true}}}))
			svc.Register()
			for _, ev := range events {
				ev.LibraryID, ev.OccurredAt = "lib1", time.Now()
				require.NoError(t, bus.Publish(ctx, ev))
			}
			svc.FlushBatches()

			in, err := repo.ListByProfile(ctx, "p1", false, 0, 0)
			require.NoError(t, err)
			assert.Len(t, in, 1)
			out, err := repo.ListByProfile(ctx, "p2", false, 0, 0)
			require.NoError(t, err)
			assert.Empty(t, out)
		})
	}
}

func TestMediaItemAdded_AudienceLookupFailureNotifiesNobody(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := notiffakes.NewFakeNotificationRepository()
	profiles := userfakes.NewFakeProfileRepository()
	require.NoError(t, profiles.Create(ctx, &user.Profile{ID: "p1", UserID: "u1", Name: "In"}))
	bus := sharedfakes.NewFakeEventBus()
	appnotification.NewCommandService(repo, notiffakes.NewFakeSettingsRepository(), notiffakes.NewFakeWatchHistoryAnalyzer(), profiles, bus,
		appnotification.WithLibraryAudience(stubAudience{err: errors.New("down")})).Register()
	require.NoError(t, bus.Publish(ctx, libevent.MediaItemAdded{MediaItemID: "m1", LibraryID: "lib1", Title: "Film", Type: libevent.MediaItemType(libevent.Movie), OccurredAt: time.Now()}))

	got, err := repo.ListByProfile(ctx, "p1", false, 0, 0)
	require.NoError(t, err)
	assert.Empty(t, got)
}

// A click on a push leads where the same row leads in the app.
func TestPush_CarriesWhereTheClickLeads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	profiles := userfakes.NewFakeProfileRepository()
	require.NoError(t, profiles.Create(ctx, &user.Profile{ID: "p1", UserID: "u1", Name: "In"}))
	subs := notiffakes.NewFakePushSubscriptionRepository()
	require.NoError(t, subs.Upsert(ctx, "u1", "p1", "https://push.example.com/1", "k", "a", ""))
	sender := notiffakes.NewFakePushSender()
	bus := sharedfakes.NewFakeEventBus()
	appnotification.NewCommandService(notiffakes.NewFakeNotificationRepository(), notiffakes.NewFakeSettingsRepository(), notiffakes.NewFakeWatchHistoryAnalyzer(), profiles, bus,
		appnotification.WithPush(sender, subs)).Register()
	require.NoError(t, bus.Publish(ctx, libevent.MediaItemAdded{MediaItemID: "m1", LibraryID: "lib1", Title: "Film", Type: libevent.MediaItemType(libevent.Movie), OccurredAt: time.Now()}))

	require.Len(t, sender.Calls, 1)
	assert.Equal(t, "/media/m1", sender.Calls[0].Data["url"])
}
