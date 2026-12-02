package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
)

// Every transition of a hand-over is conditional, and a plugin's report is
// written only on a request entrusted to it that is still approved.
func TestMediaRequestFulfillmentRepo_Transitions(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "fulfil")
	store := postgres.NewMediaRequestFulfillmentRepository(db)
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	require.NoError(t, repo.Create(ctx, newTestRequest("req-a", "603", mediarequest.StatusApproved, uid, pid)))
	require.NoError(t, repo.Create(ctx, newTestRequest("req-b", "604", mediarequest.StatusPending, uid, pid)))

	ok, err := store.Entrust(ctx, "req-a", "plg-radarr", at)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = store.Entrust(ctx, "req-a", "plg-other", at)
	require.NoError(t, err)
	assert.False(t, ok, "a pending hand-over is not re-entrusted")

	due, err := store.Due(ctx, at, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	assert.Equal(t, "plg-radarr", due[0].PluginID)

	// Reports before the hand-over went out are refused as closed.
	w, err := store.SetProgress(ctx, "req-a", 1, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressQueued, At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressClosed, w)

	ok, err = store.Claim(ctx, "req-a", at)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = store.Claim(ctx, "req-a", at)
	require.NoError(t, err)
	assert.False(t, ok, "claimed twice")

	require.NoError(t, store.Settle(ctx, "req-a", mediarequest.SettleOutcome{State: mediarequest.FulfillUncertain, Error: "no answer"}, at))
	ok, err = store.Entrust(ctx, "req-a", "plg-radarr", at)
	require.NoError(t, err)
	assert.False(t, ok, "an uncertain hand-over is never re-armed by an approval")
	due, err = store.Due(ctx, at.Add(48*time.Hour), 10)
	require.NoError(t, err)
	assert.Empty(t, due)

	// The entrusted plugin may report; another may not; a request entrusted
	// to nobody is not entrusted.
	w, err = store.SetProgress(ctx, "req-a", 1, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressDownloading, Percent: 40, Message: "half", At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressWritten, w)
	w, err = store.SetProgress(ctx, "req-a", 1, "plg-other", mediarequest.Progress{Status: mediarequest.ProgressFailed, At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressNotEntrusted, w)
	w, err = store.SetProgress(ctx, "req-b", 1, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressQueued, At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressNotEntrusted, w)

	// A final report (imported, failed) closes the request to the plugin.
	require.NoError(t, repo.Create(ctx, newTestRequest("req-c", "606", mediarequest.StatusApproved, uid, pid)))
	_, err = store.Entrust(ctx, "req-c", "plg-radarr", at)
	require.NoError(t, err)
	_, err = store.Claim(ctx, "req-c", at)
	require.NoError(t, err)
	require.NoError(t, store.Settle(ctx, "req-c", mediarequest.SettleOutcome{State: mediarequest.FulfillAccepted}, at))
	w, err = store.SetProgress(ctx, "req-c", 1, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressImported, At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressWritten, w)
	w, err = store.SetProgress(ctx, "req-c", 1, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressDownloading, Percent: 5, At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressClosed, w)

	got, err := store.Get(ctx, "req-a")
	require.NoError(t, err)
	assert.Equal(t, mediarequest.FulfillUncertain, got.State)
	assert.Equal(t, mediarequest.ProgressDownloading, got.ProgressStatus)
	assert.Equal(t, 40, got.Progress)
	assert.Equal(t, 1, got.Attempts)

	// The administrator: confirm, then nothing more to resend.
	ok, err = store.Confirm(ctx, "req-a", at)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = store.Rearm(ctx, "req-a", "plg-radarr", at)
	require.NoError(t, err)
	assert.False(t, ok)

	// Once the request is no longer approved, the plugin's reports are closed.
	_, err = db.ExecContext(ctx, `UPDATE media_requests SET status = 'rejected' WHERE id = 'req-a'`)
	require.NoError(t, err)
	w, err = store.SetProgress(ctx, "req-a", 1, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressImported, At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressClosed, w)

	// Done re-arms on the next approval, with the earlier reports cleared.
	require.NoError(t, store.MarkDone(ctx, "req-a", at))
	ok, err = store.Entrust(ctx, "req-a", "plg-other", at)
	require.NoError(t, err)
	assert.True(t, ok)
	got, err = store.Get(ctx, "req-a")
	require.NoError(t, err)
	assert.Equal(t, mediarequest.FulfillPending, got.State)
	assert.Equal(t, "plg-other", got.PluginID)
	assert.Empty(t, string(got.ProgressStatus))
	assert.Zero(t, got.Attempts)

	// A stop while sending: uncertain at the next start.
	_, err = store.Claim(ctx, "req-a", at)
	require.NoError(t, err)
	ids, err := store.RecoverSending(ctx, "stopped", at)
	require.NoError(t, err)
	assert.Equal(t, []string{"req-a"}, ids)

	m, err := store.ByRequestIDs(ctx, []string{"req-a", "req-b"})
	require.NoError(t, err)
	assert.Len(t, m, 1)
	ids, err = store.RecoverSending(ctx, "stopped", at)
	require.NoError(t, err)
	assert.Empty(t, ids)

	// The request gone, its hand-over goes with it.
	require.NoError(t, repo.Delete(ctx, "req-a"))
	_, err = store.Get(ctx, "req-a")
	assert.ErrorIs(t, err, mediarequest.ErrFulfillmentNotFound)
}

func TestMediaRequestFulfillmentRepo_Setting(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	store := postgres.NewMediaRequestFulfillmentRepository(db)
	id, err := store.FulfillerPluginID(ctx)
	require.NoError(t, err)
	assert.Empty(t, id)
	require.NoError(t, store.SetFulfillerPluginID(ctx, "plg-radarr"))
	id, err = store.FulfillerPluginID(ctx)
	require.NoError(t, err)
	assert.Equal(t, "plg-radarr", id)
	require.NoError(t, store.SetFulfillerPluginID(ctx, ""))
	id, err = store.FulfillerPluginID(ctx)
	require.NoError(t, err)
	assert.Empty(t, id)
}

// A request the plugin reported failed is sent again as the next
// generation; a report on the earlier one is superseded, and the key of
// the requester references is created once.
func TestMediaRequestFulfillmentRepo_ResendAfterFailedIsANewGeneration(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "regen")
	store := postgres.NewMediaRequestFulfillmentRepository(db)
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	require.NoError(t, repo.Create(ctx, newTestRequest("req-f", "700", mediarequest.StatusApproved, uid, pid)))

	_, err := store.Entrust(ctx, "req-f", "plg-radarr", at)
	require.NoError(t, err)
	_, err = store.Claim(ctx, "req-f", at)
	require.NoError(t, err)
	require.NoError(t, store.Settle(ctx, "req-f", mediarequest.SettleOutcome{State: mediarequest.FulfillAccepted}, at))

	// Taken and going: not resendable.
	ok, err := store.Rearm(ctx, "req-f", "plg-radarr", at)
	require.NoError(t, err)
	assert.False(t, ok)

	w, err := store.SetProgress(ctx, "req-f", 1, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressFailed, Message: "no release", At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressWritten, w)

	ok, err = store.Rearm(ctx, "req-f", "plg-radarr", at)
	require.NoError(t, err)
	assert.True(t, ok, "a request the plugin reported failed can be sent again")
	got, err := store.Get(ctx, "req-f")
	require.NoError(t, err)
	assert.Equal(t, 2, got.Generation)
	assert.Equal(t, mediarequest.FulfillPending, got.State)
	assert.Empty(t, string(got.ProgressStatus))
	assert.Equal(t, "req-f.2", got.HandoverID())

	_, err = store.Claim(ctx, "req-f", at)
	require.NoError(t, err)
	w, err = store.SetProgress(ctx, "req-f", 1, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressDownloading, At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressSuperseded, w)
	w, err = store.SetProgress(ctx, "req-f", 3, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressDownloading, At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressNotEntrusted, w)
	w, err = store.SetProgress(ctx, "req-f", 2, "plg-radarr", mediarequest.Progress{Status: mediarequest.ProgressQueued, At: at})
	require.NoError(t, err)
	assert.Equal(t, mediarequest.ProgressWritten, w)

	k1, err := store.RequesterRefKey(ctx)
	require.NoError(t, err)
	k2, err := store.RequesterRefKey(ctx)
	require.NoError(t, err)
	assert.Len(t, k1, 32)
	assert.Equal(t, k1, k2, "the key is created once")
}
