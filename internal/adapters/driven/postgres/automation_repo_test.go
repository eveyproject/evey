package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
)

func newTestAutomation(id, createdBy string) *automation.Automation {
	now := time.Now().UTC().Truncate(time.Millisecond)
	return &automation.Automation{
		ID: id, Name: "Movies to the manager " + id, Enabled: true, Trigger: automation.TriggerRequestApproved,
		Filter: automation.Filter{MediaType: "movie", LibraryID: "lib-1", UserID: "usr-1"},
		Action: automation.ActionHTTP, Method: "POST", Scheme: "http", Host: "radarr", Port: 7878,
		PathTemplate: "/api/v3/movie?src={{title}}", Network: automation.NetworkLAN, PinnedIP: "", DynamicDNS: true,
		Headers: map[string]string{"Content-Type": "application/json", "X-Tag": "evey"}, BodyTemplate: `{"tmdbId":{{tmdb_id}}}`,
		InjectMode: automation.InjectHeader, InjectName: "X-Api-Key", InjectTemplate: "{key}", Secret: "evey:enc:v1:sealed",
		CreatedBy: createdBy, CreatedAt: now, UpdatedAt: now,
	}
}

func TestAutomationRepo_RoundTripAndLifecycle(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	u := newTestUser("autuser")
	require.NoError(t, postgres.NewUserRepository(db).Create(ctx, u))
	repo := postgres.NewAutomationRepository(db)

	a := newTestAutomation("aut-1", string(u.ID))
	require.NoError(t, repo.Upsert(ctx, a))
	got, err := repo.Get(ctx, "aut-1")
	require.NoError(t, err)
	assert.Equal(t, a.Headers, got.Headers)
	assert.Equal(t, a.Filter, got.Filter)
	assert.Equal(t, a.PathTemplate, got.PathTemplate)
	assert.Equal(t, a.Secret, got.Secret)
	assert.Equal(t, string(u.ID), got.CreatedBy)
	assert.True(t, got.DynamicDNS)
	assert.True(t, a.CreatedAt.Equal(got.CreatedAt))

	// An unknown creator is stored as nobody, not refused.
	b := newTestAutomation("aut-2", "usr-gone")
	b.Name = "another"
	b.Headers = nil
	require.NoError(t, repo.Upsert(ctx, b))
	got, err = repo.Get(ctx, "aut-2")
	require.NoError(t, err)
	assert.Empty(t, got.CreatedBy)
	assert.Empty(t, got.Headers)

	// A change keeps the row and replaces every field it carries.
	a.Name, a.Port, a.Network, a.PinnedIP, a.DynamicDNS = "renamed", 7879, automation.NetworkLAN, "192.168.1.20", false
	a.Headers = map[string]string{"X-Other": "1"}
	require.NoError(t, repo.Upsert(ctx, a))
	got, err = repo.Get(ctx, "aut-1")
	require.NoError(t, err)
	assert.Equal(t, "renamed", got.Name)
	assert.Equal(t, 7879, got.Port)
	assert.Equal(t, "192.168.1.20", got.PinnedIP)
	assert.Equal(t, map[string]string{"X-Other": "1"}, got.Headers)

	all, err := repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Equal(t, "another", all[0].Name, "listed by name, case-insensitive")

	require.NoError(t, repo.SetEnabled(ctx, "aut-1", false))
	got, err = repo.Get(ctx, "aut-1")
	require.NoError(t, err)
	assert.False(t, got.Enabled)
	require.ErrorIs(t, repo.SetEnabled(ctx, "nope", true), automation.ErrNotFound)

	removed, err := repo.Delete(ctx, "aut-2")
	require.NoError(t, err)
	assert.True(t, removed)
	removed, err = repo.Delete(ctx, "aut-2")
	require.NoError(t, err)
	assert.False(t, removed)
	_, err = repo.Get(ctx, "aut-2")
	require.ErrorIs(t, err, automation.ErrNotFound)
}

func TestAutomationRepo_ConstraintsRefuseWhatTheServiceNeverWrites(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo := postgres.NewAutomationRepository(db)
	for name, mutate := range map[string]func(a *automation.Automation){
		"network": func(a *automation.Automation) { a.Network = "internet" },
		"action":  func(a *automation.Automation) { a.Action = "shell" },
		"scheme":  func(a *automation.Automation) { a.Scheme = "ftp" },
		"port":    func(a *automation.Automation) { a.Port = 70000 },
		"inject":  func(a *automation.Automation) { a.InjectMode = "cookie" },
		"name":    func(a *automation.Automation) { a.Name = "" },
	} {
		a := newTestAutomation("aut-bad-"+name, "")
		mutate(a)
		require.Error(t, repo.Upsert(ctx, a), name)
	}
}

func TestAutomationRepo_HistoryReplacesAResendAndKeepsTheNewest500(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo := postgres.NewAutomationRepository(db)
	queue := postgres.NewAutomationQueue(db)
	require.NoError(t, repo.Upsert(ctx, newTestAutomation("aut-1", "")))

	base := time.Now().UTC().Truncate(time.Millisecond)
	d := &automation.Delivery{ID: "d-1", AutomationID: "aut-1", Event: "media.request.answered", RequestID: "req-1",
		Error: "connection failed", Outcome: automation.OutcomeUncertain, Attempts: 1, SentAt: base}
	require.NoError(t, repo.Create(ctx, d))
	// The send is held in the queue: the history says it can be resent.
	ok, err := queue.Enqueue(ctx, &automation.QueuedSend{ID: "d-1", AutomationID: "aut-1", Event: d.Event, Payload: "{}",
		Vars: automation.Vars{}, NextAttemptAt: base, CreatedAt: base}, 10)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, queue.SetState(ctx, "d-1", automation.QueueHeld, 1, base))
	list, err := repo.ListByAutomation(ctx, "aut-1", 10)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, automation.OutcomeUncertain, list[0].Outcome)
	assert.True(t, list[0].Resendable)
	assert.Equal(t, "req-1", list[0].RequestID)

	// The resend's outcome replaces the first one, same id.
	d.StatusCode, d.Error, d.Outcome, d.Attempts, d.SentAt = 201, "", automation.OutcomeDelivered, 1, base.Add(time.Minute)
	require.NoError(t, repo.Create(ctx, d))
	require.NoError(t, queue.Delete(ctx, "d-1"))
	list, err = repo.ListByAutomation(ctx, "aut-1", 10)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, 201, list[0].StatusCode)
	assert.Equal(t, automation.OutcomeDelivered, list[0].Outcome)
	assert.False(t, list[0].Resendable)

	for i := range 505 {
		require.NoError(t, repo.Create(ctx, &automation.Delivery{ID: fmt.Sprintf("h-%03d", i), AutomationID: "aut-1",
			Event: "x", Outcome: automation.OutcomeDelivered, SentAt: base.Add(time.Duration(i+2) * time.Minute)}))
	}
	var n int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM automation_deliveries WHERE automation_id = 'aut-1'`).Scan(&n))
	assert.Equal(t, 500, n)
	list, err = repo.ListByAutomation(ctx, "aut-1", 2)
	require.NoError(t, err)
	assert.Equal(t, "h-504", list[0].ID, "newest first")

	// A delivery of an automation that is gone is not stored.
	require.NoError(t, repo.Create(ctx, &automation.Delivery{ID: "orphan", AutomationID: "aut-gone", Event: "x", SentAt: base}))
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM automation_deliveries WHERE id = 'orphan'`).Scan(&n))
	assert.Zero(t, n)

	// Deleting the automation takes its history and its queue with it.
	require.NoError(t, repo.Upsert(ctx, newTestAutomation("aut-2", "")))
	_, err = queue.Enqueue(ctx, &automation.QueuedSend{ID: "q-2", AutomationID: "aut-2", Event: "x", Payload: "{}",
		Vars: automation.Vars{}, NextAttemptAt: base, CreatedAt: base}, 10)
	require.NoError(t, err)
	_, err = repo.Delete(ctx, "aut-1")
	require.NoError(t, err)
	_, err = repo.Delete(ctx, "aut-2")
	require.NoError(t, err)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM automation_deliveries) + (SELECT count(*) FROM automation_queue)`).Scan(&n))
	assert.Zero(t, n)
}

func queuedSend(id, automationID string, at time.Time) *automation.QueuedSend {
	return &automation.QueuedSend{ID: id, AutomationID: automationID, Event: "media.request.answered", RequestID: "req-" + id,
		// Kept byte for byte: the webhook body and its signature are built from it.
		Payload:       `{"RequestID":"req-1",  "Title":"Amélie"}`,
		Vars:          automation.Vars{"title": {Text: `Amélie "2001"`}, "seasons": {Text: "[1,2]", Raw: true}},
		NextAttemptAt: at, CreatedAt: at}
}

func queueState(t *testing.T, db *sql.DB, id string) (string, int) {
	t.Helper()
	var state string
	var attempts int
	err := db.QueryRowContext(context.Background(), `SELECT state, attempts FROM automation_queue WHERE id = $1`, id).Scan(&state, &attempts)
	if err == sql.ErrNoRows {
		return "", 0
	}
	require.NoError(t, err)
	return state, attempts
}

func TestAutomationQueue_ClaimSendHoldAndResend(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, postgres.NewAutomationRepository(db).Upsert(ctx, newTestAutomation("aut-1", "")))
	q := postgres.NewAutomationQueue(db)
	now := time.Now().UTC().Truncate(time.Millisecond)

	_, ok, err := q.Next(ctx)
	require.NoError(t, err)
	assert.False(t, ok, "an empty queue has nothing due")

	for i, id := range []string{"a", "b", "c"} {
		added, eerr := q.Enqueue(ctx, queuedSend(id, "aut-1", now.Add(time.Duration(i)*time.Second)), 3)
		require.NoError(t, eerr)
		require.True(t, added)
	}
	added, err := q.Enqueue(ctx, queuedSend("d", "aut-1", now), 3)
	require.NoError(t, err)
	assert.False(t, added, "a full queue refuses")
	added, err = q.Enqueue(ctx, queuedSend("a", "aut-1", now), 10)
	require.NoError(t, err)
	assert.False(t, added, "the same send is queued once")

	next, ok, err := q.Next(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, next.Equal(now))

	claimed, err := q.Claim(ctx, now.Add(1500*time.Millisecond), 10)
	require.NoError(t, err)
	require.Len(t, claimed, 2, "only the due sends")
	assert.Equal(t, "a", claimed[0].ID, "oldest first")
	// Byte for byte, spaces included: not compared as JSON.
	assert.Zero(t, strings.Compare(`{"RequestID":"req-1",  "Title":"Amélie"}`, claimed[0].Payload), "payload %s", claimed[0].Payload)
	assert.Equal(t, `Amélie "2001"`, claimed[0].Vars["title"].Text)
	assert.True(t, claimed[0].Vars["seasons"].Raw)
	assert.Equal(t, "req-a", claimed[0].RequestID)
	again, err := q.Claim(ctx, now.Add(time.Hour), 10)
	require.NoError(t, err)
	require.Len(t, again, 1, "a claimed send is not claimed twice")
	assert.Equal(t, "c", again[0].ID)

	// a: connected, then held as uncertain; b: never connected, back to pending.
	require.NoError(t, q.MarkSent(ctx, "a"))
	st, _ := queueState(t, db, "a")
	assert.Equal(t, automation.QueueSent, st)
	require.NoError(t, q.SetState(ctx, "a", automation.QueueHeld, 1, now))
	require.ErrorIs(t, q.MarkSent(ctx, "a"), automation.ErrNotFound, "a held send is never marked sent")
	require.NoError(t, q.SetState(ctx, "b", automation.QueuePending, 1, now.Add(time.Minute)))
	st, attempts := queueState(t, db, "b")
	assert.Equal(t, automation.QueuePending, st)
	assert.Equal(t, 1, attempts)

	// Only a held send of that automation is resent, due now, attempts reset.
	ok, err = q.Requeue(ctx, "aut-other", "a", now)
	require.NoError(t, err)
	assert.False(t, ok)
	ok, err = q.Requeue(ctx, "aut-1", "b", now)
	require.NoError(t, err)
	assert.False(t, ok, "a pending send is not resent")
	ok, err = q.Requeue(ctx, "aut-1", "a", now)
	require.NoError(t, err)
	assert.True(t, ok)
	st, attempts = queueState(t, db, "a")
	assert.Equal(t, automation.QueuePending, st)
	assert.Zero(t, attempts)

	require.NoError(t, q.Delete(ctx, "a"))
	st, _ = queueState(t, db, "a")
	assert.Empty(t, st)
}

// At start, a send claimed and never connected is pending again; one a
// connection was made for is returned untouched for the service to decide.
func TestAutomationQueue_RecoverAndPrune(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, postgres.NewAutomationRepository(db).Upsert(ctx, newTestAutomation("aut-1", "")))
	q := postgres.NewAutomationQueue(db)
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, id := range []string{"claimed", "connected", "waiting", "resent"} {
		_, err := q.Enqueue(ctx, queuedSend(id, "aut-1", now), 10)
		require.NoError(t, err)
	}
	claimed, err := q.Claim(ctx, now, 10)
	require.NoError(t, err)
	require.Len(t, claimed, 4)
	require.NoError(t, q.MarkSent(ctx, "connected"))
	require.NoError(t, q.SetState(ctx, "waiting", automation.QueuePending, 1, now.Add(time.Hour)))
	require.NoError(t, q.SetState(ctx, "resent", automation.QueueHeld, 1, now))

	inflight, err := q.Recover(ctx)
	require.NoError(t, err)
	require.Len(t, inflight, 1)
	assert.Equal(t, "connected", inflight[0].ID)
	st, _ := queueState(t, db, "claimed")
	assert.Equal(t, automation.QueuePending, st)
	st, _ = queueState(t, db, "connected")
	assert.Equal(t, automation.QueueSent, st, "left for the service")

	// Prune: a held send past its retention goes; a pending one created too
	// long ago goes and is returned for the history.
	require.NoError(t, q.SetState(ctx, "connected", automation.QueueHeld, 1, now))
	_, err = db.ExecContext(ctx, `UPDATE automation_queue SET updated_at = now() - interval '8 days' WHERE id = 'connected'`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE automation_queue SET created_at = now() - interval '2 days', updated_at = now() - interval '2 days' WHERE id IN ('waiting', 'resent')`)
	require.NoError(t, err)
	// A send resent by the administrator after a day is not dropped for its age.
	ok, err := q.Requeue(ctx, "aut-1", "resent", time.Now())
	require.NoError(t, err)
	require.True(t, ok)
	expired, err := q.Prune(ctx, time.Now().Add(-7*24*time.Hour), time.Now().Add(-24*time.Hour))
	require.NoError(t, err)
	require.Len(t, expired, 1)
	assert.Equal(t, "waiting", expired[0].ID)
	for _, id := range []string{"connected", "waiting"} {
		st, _ = queueState(t, db, id)
		assert.Empty(t, st, id)
	}
	st, _ = queueState(t, db, "claimed")
	assert.Equal(t, automation.QueuePending, st, "a recent pending send stays")
	st, _ = queueState(t, db, "resent")
	assert.Equal(t, automation.QueuePending, st, "a resent send stays")
}

// A send left connected that nothing settled for a day is dropped and
// returned; one connected a moment ago, in flight, stays.
func TestAutomationQueue_PruneDropsAConnectedSendNothingSettled(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, postgres.NewAutomationRepository(db).Upsert(ctx, newTestAutomation("aut-1", "")))
	q := postgres.NewAutomationQueue(db)
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, id := range []string{"stale", "inflight"} {
		_, err := q.Enqueue(ctx, queuedSend(id, "aut-1", now), 10)
		require.NoError(t, err)
	}
	_, err := q.Claim(ctx, now, 10)
	require.NoError(t, err)
	require.NoError(t, q.MarkSent(ctx, "stale"))
	require.NoError(t, q.MarkSent(ctx, "inflight"))
	_, err = db.ExecContext(ctx, `UPDATE automation_queue SET updated_at = now() - interval '25 hours' WHERE id = 'stale'`)
	require.NoError(t, err)

	expired, err := q.Prune(ctx, time.Now().Add(-7*24*time.Hour), time.Now().Add(-24*time.Hour))
	require.NoError(t, err)
	require.Len(t, expired, 1)
	assert.Equal(t, "stale", expired[0].ID)
	assert.Equal(t, automation.QueueSent, expired[0].State)
	st, _ := queueState(t, db, "stale")
	assert.Empty(t, st)
	st, _ = queueState(t, db, "inflight")
	assert.Equal(t, automation.QueueSent, st, "a send in flight stays")
}

// The follow-up columns of a request: the automation it went to (forgotten,
// not refused, when that automation is deleted) and its arrival, once.
func TestMediaRequestRepo_OutcomeAndAvailable(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	repo, uid, pid := seedRequestOwner(t, db, "fu")
	require.NoError(t, repo.Create(ctx, newTestRequest("req-1", "10378", mediarequest.StatusApproved, uid, pid)))
	require.NoError(t, postgres.NewAutomationRepository(db).Upsert(ctx, newTestAutomation("aut-1", "")))

	sent := time.Now().UTC().Truncate(time.Millisecond)
	require.NoError(t, repo.SetOutcome(ctx, "req-1", mediarequest.Outcome{AutomationID: "aut-1", AutomationName: "Movies", StatusCode: 201, SentAt: sent}))
	got, err := repo.GetByID(ctx, "req-1")
	require.NoError(t, err)
	assert.Equal(t, "aut-1", got.AutomationID)
	assert.Equal(t, "Movies", got.AutomationName)
	assert.Equal(t, 201, got.AutomationStatusCode)
	require.NotNil(t, got.AutomationSentAt)

	// An unknown automation is recorded by name only.
	require.NoError(t, repo.SetOutcome(ctx, "req-1", mediarequest.Outcome{AutomationID: "aut-gone", AutomationName: "Old", Error: "HTTP 500", SentAt: sent}))
	got, err = repo.GetByID(ctx, "req-1")
	require.NoError(t, err)
	assert.Empty(t, got.AutomationID)
	assert.Equal(t, "HTTP 500", got.AutomationError)

	require.NoError(t, repo.SetOutcome(ctx, "req-1", mediarequest.Outcome{AutomationID: "aut-1", AutomationName: "Movies", StatusCode: 201, SentAt: sent}))
	_, err = postgres.NewAutomationRepository(db).Delete(ctx, "aut-1")
	require.NoError(t, err)
	got, err = repo.GetByID(ctx, "req-1")
	require.NoError(t, err)
	assert.Empty(t, got.AutomationID, "the deleted automation is forgotten")
	assert.Equal(t, "Movies", got.AutomationName, "its name stays")

	moved, err := repo.MarkAvailable(ctx, "req-1", "itm-1", sent)
	require.NoError(t, err)
	assert.True(t, moved)
	moved, err = repo.MarkAvailable(ctx, "req-1", "itm-2", sent)
	require.NoError(t, err)
	assert.False(t, moved, "available once")
	got, err = repo.GetByID(ctx, "req-1")
	require.NoError(t, err)
	assert.Equal(t, mediarequest.StatusAvailable, got.Status)
	assert.Equal(t, "itm-1", got.MediaItemID)
	require.NotNil(t, got.AvailableAt)

	require.NoError(t, repo.Create(ctx, newTestRequest("req-2", "999", mediarequest.StatusRejected, uid, pid)))
	moved, err = repo.MarkAvailable(ctx, "req-2", "itm-3", sent)
	require.NoError(t, err)
	assert.False(t, moved, "a closed request stays closed")
}
