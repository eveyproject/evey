package mediarequest_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	"github.com/eveyproject/evey/internal/domain/activity"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	mrfakes "github.com/eveyproject/evey/internal/domain/mediarequest/fakes"
	"github.com/eveyproject/evey/internal/domain/plugin"
	pluginfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

type askCall struct {
	plugin, event string
	payload       map[string]any
}

type fakeAudit struct {
	mu      sync.Mutex
	entries []*activity.AuditLogEntry
}

func (a *fakeAudit) CreateAuditEntry(_ context.Context, e *activity.AuditLogEntry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
	return nil
}

type fakeExternals struct{}

func (fakeExternals) ExternalIDs(_ context.Context, tmdbID string, mt mediarequest.MediaType) (string, string, []int, error) {
	if mt == mediarequest.MediaTypeTV {
		return "tt0903747", "81189", []int{1, 2}, nil
	}
	return "tt0133093", "", nil, nil
}

type fulfillEnv struct {
	t        *testing.T
	repo     *mrfakes.FakeRepository
	store    *mrfakes.FakeFulfillments
	plugins  *pluginfakes.FakePluginRepository
	runner   *pluginfakes.FakePluginRunner
	bus      *sharedfakes.FakeEventBus
	svc      *appmediarequest.Service
	f        *appmediarequest.Fulfiller
	audit    *fakeAudit
	now      time.Time
	mu       sync.Mutex
	asks     []askCall
	reply    plugin.Answer
	askErr   error
	answerFn func(askCall) (plugin.Answer, error)
	user     string // the requester of create, "usr-1" when empty
}

func newFulfillEnv(t *testing.T, demo bool) *fulfillEnv {
	t.Helper()
	e := &fulfillEnv{t: t, repo: mrfakes.NewFakeRepository(), plugins: pluginfakes.NewFakePluginRepository(),
		runner: pluginfakes.NewFakePluginRunner(), bus: sharedfakes.NewFakeEventBus(), audit: &fakeAudit{},
		now:   time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		reply: plugin.Answer{Handled: true, RequestFulfill: &plugin.RequestFulfillAnswer{Accepted: true, ExternalRef: "radarr-42", Message: "Added"}}}
	e.store = mrfakes.NewFakeFulfillments(e.repo)
	e.runner.AskFunc = func(_ context.Context, pluginID, event string, payload map[string]any, _ time.Duration) (plugin.Answer, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		c := askCall{pluginID, event, payload}
		e.asks = append(e.asks, c)
		if e.answerFn != nil {
			return e.answerFn(c)
		}
		return e.reply, e.askErr
	}
	for _, p := range []*plugin.Plugin{
		{ID: "plg-radarr", Name: "radarr", Enabled: true, Status: plugin.Running, Capabilities: []string{plugin.CapabilityRequestFulfiller}},
		{ID: "plg-other", Name: "other", Enabled: true, Status: plugin.Running, Capabilities: []string{plugin.CapabilityRequestFulfiller}},
		{ID: "plg-meta", Name: "meta", Enabled: true, Status: plugin.Running, Capabilities: []string{plugin.CapabilityMetadataProvider}},
	} {
		if err := e.plugins.Create(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	e.svc = appmediarequest.NewService(e.repo, mrfakes.NewFakeAccess(true), nil, e.bus)
	e.f = appmediarequest.NewFulfiller(appmediarequest.FulfillerDeps{
		Requests: e.repo, Store: e.store, Setting: e.store, Plugins: e.plugins, Runner: e.runner,
		External: fakeExternals{}, Audit: e.audit, Demo: demo,
	})
	appmediarequest.SetFulfillerClock(e.f, func() time.Time { return e.now })
	e.f.Subscribe(e.bus)
	return e
}

func (e *fulfillEnv) designate(id string) {
	e.t.Helper()
	if err := e.store.SetFulfillerPluginID(context.Background(), id); err != nil {
		e.t.Fatal(err)
	}
}

func (e *fulfillEnv) create(mt mediarequest.MediaType, providerID string) *mediarequest.Request {
	e.t.Helper()
	user := e.user
	if user == "" {
		user = "usr-1"
	}
	provider := "tmdb"
	if mt == mediarequest.MediaTypeMusic {
		provider = "musicbrainz"
	}
	r, err := e.svc.CreateRequest(context.Background(), shared.ProfileID("pro-1"), user, appmediarequest.CreateInput{
		MediaType: mt, Provider: provider, ProviderID: providerID, Title: "Title " + providerID, Year: new(1999),
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *fulfillEnv) answer(id string, st mediarequest.Status) {
	e.t.Helper()
	if _, err := e.svc.Answer(context.Background(), id, st, "", "pro-admin"); err != nil {
		e.t.Fatal(err)
	}
}

// ho is the request_id the plugin was handed for a request: its current
// hand-over, or the first one when it was never handed over.
func (e *fulfillEnv) ho(requestID string) string {
	if row := e.store.Row(requestID); row != nil {
		return row.HandoverID()
	}
	return requestID + ".1"
}

func (e *fulfillEnv) asked() []askCall {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]askCall(nil), e.asks...)
}

// Only an approved request reaches the plugin, and only the designated one;
// a created, rejected or deferred one never does.
func TestFulfiller_OnlyApprovedRequestsReachTheDesignatedPlugin(t *testing.T) {
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	ctx := context.Background()

	pending := e.create(mediarequest.MediaTypeMovie, "1")
	rejected := e.create(mediarequest.MediaTypeMovie, "2")
	e.answer(rejected.ID, mediarequest.StatusRejected)
	later := e.create(mediarequest.MediaTypeMovie, "3")
	e.answer(later.ID, mediarequest.StatusLater)
	e.f.RunDue(ctx)
	if got := e.asked(); len(got) != 0 {
		t.Fatalf("a request that is not approved reached a plugin: %+v", got)
	}
	for _, r := range []*mediarequest.Request{pending, rejected, later} {
		if e.store.Row(r.ID) != nil {
			t.Fatalf("request %s was entrusted without an approval", r.ID)
		}
	}

	approved := e.create(mediarequest.MediaTypeMovie, "603")
	e.answer(approved.ID, mediarequest.StatusApproved)
	e.f.RunDue(ctx)
	got := e.asked()
	if len(got) != 1 || got[0].plugin != "plg-radarr" || got[0].event != appmediarequest.FulfillEvent {
		t.Fatalf("asks %+v", got)
	}
	row := e.store.Row(approved.ID)
	if row.State != mediarequest.FulfillAccepted || row.ExternalRef != "radarr-42" || row.AnswerMessage != "Added" {
		t.Fatalf("row %+v", row)
	}
}

// The plugin reads the request it is entrusted with and nothing else: no
// note, no profile, no other request.
func TestFulfiller_PayloadCarriesOnlyTheDocumentedFields(t *testing.T) {
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	movie := e.create(mediarequest.MediaTypeMovie, "603")
	if _, err := e.svc.Answer(context.Background(), movie.ID, mediarequest.StatusApproved, "secret operator note", "pro-admin"); err != nil {
		t.Fatal(err)
	}
	series := e.create(mediarequest.MediaTypeTV, "1396")
	e.answer(series.ID, mediarequest.StatusApproved)
	e.f.RunDue(context.Background())
	got := e.asked()
	if len(got) != 2 {
		t.Fatalf("asks %d", len(got))
	}
	allowed := map[string]bool{"request_id": true, "media_type": true, "provider_ids": true, "title": true, "year": true, "seasons": true, "requested_by": true}
	for _, c := range got {
		for k := range c.payload {
			if !allowed[k] {
				t.Errorf("payload carries %q", k)
			}
		}
		if strings.Contains(fmt.Sprint(c.payload), "secret operator note") || strings.Contains(fmt.Sprint(c.payload), "pro-1") {
			t.Errorf("payload leaks the note or the profile: %v", c.payload)
		}
	}
	byID := map[string]map[string]any{}
	for _, c := range got {
		byID[c.payload["request_id"].(string)] = c.payload
	}
	m := byID[movie.ID+".1"]
	if m["media_type"] != "movie" || m["title"] != "Title 603" || m["year"] != float64(1999) {
		t.Fatalf("movie payload %v", m)
	}
	if ids := m["provider_ids"].(map[string]any); ids["tmdb"] != "603" || ids["imdb"] != "tt0133093" {
		t.Fatalf("movie ids %v", ids)
	}
	if _, ok := m["seasons"]; ok {
		t.Fatalf("a movie has no seasons: %v", m)
	}
	s := byID[series.ID+".1"]
	if s["media_type"] != "series" || fmt.Sprint(s["seasons"]) != "[1 2]" || s["provider_ids"].(map[string]any)["tvdb"] != "81189" {
		t.Fatalf("series payload %v", s)
	}
}

// Nothing is handed over without a designated plugin, to a plugin without
// the capability, or on a demo instance.
func TestFulfiller_NoHandOverWithoutADesignatedFulfiller(t *testing.T) {
	ctx := context.Background()
	t.Run("none designated", func(t *testing.T) {
		e := newFulfillEnv(t, false)
		r := e.create(mediarequest.MediaTypeMovie, "1")
		e.answer(r.ID, mediarequest.StatusApproved)
		e.f.RunDue(ctx)
		if len(e.asked()) != 0 || e.store.Row(r.ID) != nil {
			t.Fatal("handed over with no plugin designated")
		}
	})
	t.Run("designation refused for a plugin without the capability", func(t *testing.T) {
		e := newFulfillEnv(t, false)
		if err := e.f.SetPlugin(ctx, "plg-meta"); !errors.Is(err, appmediarequest.ErrNotFulfiller) {
			t.Fatalf("got %v", err)
		}
		if err := e.f.SetPlugin(ctx, "plg-missing"); !errors.Is(err, appmediarequest.ErrNotFulfiller) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("demo", func(t *testing.T) {
		e := newFulfillEnv(t, true)
		if err := e.f.SetPlugin(ctx, "plg-radarr"); !errors.Is(err, appmediarequest.ErrFulfillerDemo) {
			t.Fatalf("SetPlugin on a demo: %v", err)
		}
		e.designate("plg-radarr") // stored before the instance became a demo
		r := e.create(mediarequest.MediaTypeMovie, "1")
		e.answer(r.ID, mediarequest.StatusApproved)
		e.f.RunDue(ctx)
		if len(e.asked()) != 0 {
			t.Fatal("handed over on a demo instance")
		}
		if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(r.ID), "queued", 0, ""); !errors.Is(err, appmediarequest.ErrFulfillerDemo) {
			t.Fatalf("UpdateStatus on a demo: %v", err)
		}
		if err := e.f.Resend(ctx, r.ID); !errors.Is(err, appmediarequest.ErrFulfillerDemo) {
			t.Fatalf("Resend on a demo: %v", err)
		}
	})
}

const albumMBID = "f5093c06-23e3-404f-aeaa-40f72885ee3a"

// A music request is handed over like a movie: media_type "music" and the
// album's MusicBrainz id, nothing else of the request.
func TestFulfiller_MusicRequestIsHandedOver(t *testing.T) {
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	r := e.create(mediarequest.MediaTypeMusic, albumMBID)
	e.answer(r.ID, mediarequest.StatusApproved)
	e.f.RunDue(context.Background())

	got := e.asked()
	if len(got) != 1 {
		t.Fatalf("asks %+v", got)
	}
	p := got[0].payload
	if p["media_type"] != "music" || p["title"] != "Title "+albumMBID || p["year"] != float64(1999) {
		t.Fatalf("music payload %v", p)
	}
	if ids := p["provider_ids"].(map[string]any); len(ids) != 1 || ids["musicbrainz"] != albumMBID {
		t.Fatalf("music ids %v", ids)
	}
	if _, ok := p["seasons"]; ok {
		t.Fatalf("an album has no seasons: %v", p)
	}
}

// A MusicBrainz id comes from the requester's client: creation refuses a
// malformed one, and one stored before that rule never reaches the plugin.
func TestFulfiller_MalformedMusicBrainzIDIsNotSent(t *testing.T) {
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	if err := e.repo.Create(context.Background(), &mediarequest.Request{ID: "req-bad", ProfileID: "pro-1", UserID: "usr-1",
		MediaType: mediarequest.MediaTypeMusic, Provider: "musicbrainz", ProviderID: `x"}, "evil": {"`, Title: "Album",
		Status: mediarequest.StatusPending, CreatedAt: e.now, UpdatedAt: e.now}); err != nil {
		t.Fatal(err)
	}
	e.answer("req-bad", mediarequest.StatusApproved)
	e.f.RunDue(context.Background())

	got := e.asked()
	if len(got) != 1 {
		t.Fatalf("asks %+v", got)
	}
	if ids := got[0].payload["provider_ids"].(map[string]any); len(ids) != 0 {
		t.Fatalf("a malformed id was sent: %v", ids)
	}
}

// Approval and designation are checked again right before the call: a
// request rejected, or a plugin replaced, between the two is not sent.
func TestFulfiller_ChecksAgainBeforeTheCall(t *testing.T) {
	ctx := context.Background()
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	rejected := e.create(mediarequest.MediaTypeMovie, "1")
	e.answer(rejected.ID, mediarequest.StatusApproved)
	e.answer(rejected.ID, mediarequest.StatusRejected)
	replaced := e.create(mediarequest.MediaTypeMovie, "2")
	e.answer(replaced.ID, mediarequest.StatusApproved)
	e.designate("plg-other")
	e.f.RunDue(ctx)
	if got := e.asked(); len(got) != 0 {
		t.Fatalf("sent anyway: %+v", got)
	}
	if row := e.store.Row(rejected.ID); row.State != mediarequest.FulfillCancelled {
		t.Fatalf("rejected: %+v", row)
	}
	if row := e.store.Row(replaced.ID); row.State != mediarequest.FulfillCancelled {
		t.Fatalf("replaced: %+v", row)
	}
}

// A call that may have reached the plugin is never made again on its own:
// the request waits, uncertain, for the administrator. One that never left
// the host is tried again.
func TestFulfiller_UncertainIsNeverSentAgainOnItsOwn(t *testing.T) {
	ctx := context.Background()
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	e.askErr = context.DeadlineExceeded
	r := e.create(mediarequest.MediaTypeMovie, "603")
	e.answer(r.ID, mediarequest.StatusApproved)
	e.f.RunDue(ctx)
	row := e.store.Row(r.ID)
	if row.State != mediarequest.FulfillUncertain || row.Error == "" {
		t.Fatalf("row %+v", row)
	}
	// Approved again, time passes, the loop runs: still one call.
	e.answer(r.ID, mediarequest.StatusApproved)
	e.now = e.now.Add(48 * time.Hour)
	e.f.RunDue(ctx)
	if n := len(e.asked()); n != 1 {
		t.Fatalf("sent %d times", n)
	}
	// The administrator decides: sent again, once.
	e.askErr = nil
	if err := e.f.Resend(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	e.f.RunDue(ctx)
	if n := len(e.asked()); n != 2 {
		t.Fatalf("after resend: %d calls", n)
	}
	if row := e.store.Row(r.ID); row.State != mediarequest.FulfillAccepted {
		t.Fatalf("row %+v", row)
	}
	if err := e.f.Resend(ctx, r.ID); !errors.Is(err, mediarequest.ErrNotResendable) {
		t.Fatalf("resend of an accepted hand-over: %v", err)
	}

	t.Run("not delivered is tried again", func(t *testing.T) {
		e := newFulfillEnv(t, false)
		e.designate("plg-radarr")
		e.askErr = fmt.Errorf("plugin not running: %w", plugin.ErrNotDelivered)
		r := e.create(mediarequest.MediaTypeMovie, "1")
		e.answer(r.ID, mediarequest.StatusApproved)
		e.f.RunDue(ctx)
		if row := e.store.Row(r.ID); row.State != mediarequest.FulfillPending || row.NextAttemptAt == nil {
			t.Fatalf("row %+v", row)
		}
		e.f.RunDue(ctx) // not due yet
		if n := len(e.asked()); n != 1 {
			t.Fatalf("retried before its time: %d", n)
		}
		e.now = e.now.Add(time.Minute)
		e.askErr = nil
		e.f.RunDue(ctx)
		if row := e.store.Row(r.ID); row.State != mediarequest.FulfillAccepted {
			t.Fatalf("row %+v", row)
		}
	})

	t.Run("a stop while sending leaves it uncertain", func(t *testing.T) {
		e := newFulfillEnv(t, false)
		e.store.Put(&mediarequest.Fulfillment{RequestID: "req-x", PluginID: "plg-radarr", State: mediarequest.FulfillSending})
		e.f.Recover(ctx)
		if row := e.store.Row("req-x"); row.State != mediarequest.FulfillUncertain {
			t.Fatalf("row %+v", row)
		}
	})

	t.Run("the administrator confirms", func(t *testing.T) {
		e := newFulfillEnv(t, false)
		e.store.Put(&mediarequest.Fulfillment{RequestID: "req-y", PluginID: "plg-radarr", State: mediarequest.FulfillUncertain})
		if err := e.f.Confirm(ctx, "req-y"); err != nil {
			t.Fatal(err)
		}
		if err := e.f.Confirm(ctx, "req-y"); !errors.Is(err, mediarequest.ErrNotUncertain) {
			t.Fatalf("second confirm: %v", err)
		}
	})
}

// A refusal is the plugin's answer; the request is not sent again on its own.
func TestFulfiller_RefusalAndPlainText(t *testing.T) {
	ctx := context.Background()
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	e.answer2(plugin.Answer{Handled: true, RequestFulfill: &plugin.RequestFulfillAnswer{
		Accepted: false, Message: "<b>no</b>\nroot\u202efolder\x00 " + strings.Repeat("x", 600),
	}})
	r := e.create(mediarequest.MediaTypeMovie, "1")
	e.answer(r.ID, mediarequest.StatusApproved)
	e.f.RunDue(ctx)
	row := e.store.Row(r.ID)
	if row.State != mediarequest.FulfillRefused {
		t.Fatalf("row %+v", row)
	}
	if strings.ContainsAny(row.AnswerMessage, "\n\x00\u202e") || len([]rune(row.AnswerMessage)) > mediarequest.MaxFulfillMessageRunes {
		t.Fatalf("message not bounded plain text: %q", row.AnswerMessage)
	}
	if !strings.HasPrefix(row.AnswerMessage, "<b>no</b> rootfolder") {
		t.Fatalf("message %q", row.AnswerMessage)
	}
}

func (e *fulfillEnv) answer2(a plugin.Answer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reply = a
}

// The plugin writes only on the requests entrusted to it, with the fixed
// statuses; anything else is refused and audited.
func TestFulfiller_UpdateStatusIsLocked(t *testing.T) {
	ctx := context.Background()
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	mine := e.create(mediarequest.MediaTypeMovie, "603")
	e.answer(mine.ID, mediarequest.StatusApproved)
	other := e.create(mediarequest.MediaTypeMovie, "604")
	e.f.RunDue(ctx)

	if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(mine.ID), "downloading", 42, "  2 of 3\nfiles "); err != nil {
		t.Fatal(err)
	}
	row := e.store.Row(mine.ID)
	if row.ProgressStatus != mediarequest.ProgressDownloading || row.Progress != 42 || row.ProgressMessage != "2 of 3 files" {
		t.Fatalf("row %+v", row)
	}

	for _, st := range []string{"available", "approved", "", "DOWNLOADING"} {
		if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(mine.ID), st, 0, ""); !errors.Is(err, appmediarequest.ErrInvalidProgress) {
			t.Errorf("status %q: %v", st, err)
		}
	}
	for _, p := range []int{-1, 101} {
		if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(mine.ID), "queued", p, ""); !errors.Is(err, appmediarequest.ErrInvalidProgress) {
			t.Errorf("progress %d: %v", p, err)
		}
	}
	// Another plugin, a request not handed over, an unknown id.
	if err := e.f.UpdateStatus(ctx, "plg-other", e.ho(mine.ID), "failed", 0, "x"); !errors.Is(err, appmediarequest.ErrNotEntrusted) {
		t.Fatalf("other plugin: %v", err)
	}
	if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(other.ID), "queued", 0, ""); !errors.Is(err, appmediarequest.ErrNotEntrusted) {
		t.Fatalf("pending request: %v", err)
	}
	if err := e.f.UpdateStatus(ctx, "plg-radarr", "req-nope", "queued", 0, ""); !errors.Is(err, appmediarequest.ErrNotEntrusted) {
		t.Fatalf("unknown: %v", err)
	}
	if err := e.f.UpdateStatus(ctx, "plg-meta", e.ho(mine.ID), "queued", 0, ""); !errors.Is(err, appmediarequest.ErrNotFulfiller) {
		t.Fatalf("no capability: %v", err)
	}
	if row := e.store.Row(mine.ID); row.ProgressStatus != mediarequest.ProgressDownloading {
		t.Fatalf("a refused write changed the row: %+v", row)
	}
	// Audited: one entry per plugin at once, the rest counted when the minute ends.
	e.audit.mu.Lock()
	n := len(e.audit.entries)
	e.audit.mu.Unlock()
	if n != 2 {
		t.Fatalf("audit entries %d, want 2 (plg-other, plg-radarr)", n)
	}
	e.now = e.now.Add(2 * time.Minute)
	if err := e.f.UpdateStatus(ctx, "plg-radarr", "req-again", "queued", 0, ""); !errors.Is(err, appmediarequest.ErrNotEntrusted) {
		t.Fatal(err)
	}
	e.audit.mu.Lock()
	defer e.audit.mu.Unlock()
	var summary *activity.AuditLogEntry
	for _, en := range e.audit.entries {
		if en.Action != "plugin_request_status_refused" || en.ResourceType != "plugin" {
			t.Fatalf("entry %+v", en)
		}
		if *en.ResourceID == "plg-radarr" && en.Details["refused"] == 1 && fmt.Sprint(en.Details["request_ids"]) == "[req-nope (not_entrusted)]" {
			summary = en
		}
	}
	if summary == nil {
		t.Fatalf("the refusals after the first were not written: %+v", e.audit.entries)
	}

	// Closed once the request is no longer approved, or arrived.
	e.answer(mine.ID, mediarequest.StatusRejected)
	if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(mine.ID), "queued", 0, ""); !errors.Is(err, appmediarequest.ErrRequestClosed) {
		t.Fatalf("rejected: %v", err)
	}
}

// The arrival closes the hand-over; a reopened request is handed over anew.
func TestFulfiller_ArrivalClosesAndReopenHandsOverAgain(t *testing.T) {
	ctx := context.Background()
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	r := e.create(mediarequest.MediaTypeMovie, "603")
	e.answer(r.ID, mediarequest.StatusApproved)
	e.f.RunDue(ctx)
	if err := e.bus.Publish(ctx, mediarequest.RequestAvailable{RequestID: r.ID}); err != nil {
		t.Fatal(err)
	}
	if row := e.store.Row(r.ID); row.State != mediarequest.FulfillDone {
		t.Fatalf("row %+v", row)
	}
	e.answer(r.ID, mediarequest.StatusApproved)
	e.f.RunDue(ctx)
	if n := len(e.asked()); n != 2 {
		t.Fatalf("calls %d", n)
	}
}

// auditedFor lists the request ids (with their reason) the audit log names
// for a plugin.
func (e *fulfillEnv) auditedFor(pluginID string) []string {
	e.audit.mu.Lock()
	defer e.audit.mu.Unlock()
	var out []string
	for _, en := range e.audit.entries {
		if en.ResourceID != nil && *en.ResourceID == pluginID {
			if ids, ok := en.Details["request_ids"].([]string); ok {
				out = append(out, ids...)
			}
		}
	}
	return out
}

// A second plugin with the capability, installed and running but not
// designated, never receives a request: not at approval, not after a
// re-approval, not after the designation moved away from it.
func TestFulfiller_OnlyTheDesignatedPluginReceivesRequests(t *testing.T) {
	ctx := context.Background()
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	for _, id := range []string{"1", "2", "3"} {
		r := e.create(mediarequest.MediaTypeMovie, id)
		e.answer(r.ID, mediarequest.StatusApproved)
	}
	series := e.create(mediarequest.MediaTypeTV, "10")
	e.answer(series.ID, mediarequest.StatusApproved)
	e.f.RunDue(ctx)
	e.designate("plg-other")
	e.designate("plg-radarr")
	late := e.create(mediarequest.MediaTypeMovie, "4")
	e.answer(late.ID, mediarequest.StatusApproved)
	e.f.RunDue(ctx)
	got := e.asked()
	if len(got) != 5 {
		t.Fatalf("calls %d, want 5", len(got))
	}
	for _, c := range got {
		if c.plugin != "plg-radarr" {
			t.Fatalf("request.fulfill reached %s", c.plugin)
		}
	}
}

// Once the request is over, deleted, or the plugin replaced, a report on it
// is refused and written to the audit log with the reason.
func TestFulfiller_ReportsAfterTheEndAreRefusedAndAudited(t *testing.T) {
	ctx := context.Background()
	handed := func(t *testing.T, e *fulfillEnv, providerID string) *mediarequest.Request {
		t.Helper()
		r := e.create(mediarequest.MediaTypeMovie, providerID)
		e.answer(r.ID, mediarequest.StatusApproved)
		e.f.RunDue(ctx)
		if row := e.store.Row(r.ID); row == nil || row.State != mediarequest.FulfillAccepted {
			t.Fatalf("not handed over: %+v", row)
		}
		return r
	}
	t.Run("imported and failed are final", func(t *testing.T) {
		for _, final := range []string{"imported", "failed"} {
			e := newFulfillEnv(t, false)
			e.designate("plg-radarr")
			r := handed(t, e, "1")
			if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(r.ID), final, 0, ""); err != nil {
				t.Fatalf("%s: %v", final, err)
			}
			if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(r.ID), "downloading", 50, ""); !errors.Is(err, appmediarequest.ErrRequestClosed) {
				t.Fatalf("after %s: %v", final, err)
			}
			if got := e.auditedFor("plg-radarr"); len(got) != 1 || got[0] != e.ho(r.ID)+" (closed)" {
				t.Fatalf("after %s audited %v", final, got)
			}
			if row := e.store.Row(r.ID); string(row.ProgressStatus) != final {
				t.Fatalf("the refused report was written: %+v", row)
			}
		}
	})
	t.Run("cancelled before the hand-over", func(t *testing.T) {
		e := newFulfillEnv(t, false)
		e.designate("plg-radarr")
		r := e.create(mediarequest.MediaTypeMovie, "1")
		e.answer(r.ID, mediarequest.StatusApproved)
		e.answer(r.ID, mediarequest.StatusRejected)
		e.f.RunDue(ctx)
		if row := e.store.Row(r.ID); row.State != mediarequest.FulfillCancelled {
			t.Fatalf("row %+v", row)
		}
		if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(r.ID), "queued", 0, ""); !errors.Is(err, appmediarequest.ErrRequestClosed) {
			t.Fatalf("cancelled: %v", err)
		}
		if got := e.auditedFor("plg-radarr"); len(got) != 1 || got[0] != e.ho(r.ID)+" (closed)" {
			t.Fatalf("audited %v", got)
		}
	})
	t.Run("answered otherwise after the hand-over", func(t *testing.T) {
		e := newFulfillEnv(t, false)
		e.designate("plg-radarr")
		r := handed(t, e, "1")
		e.answer(r.ID, mediarequest.StatusLater)
		if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(r.ID), "queued", 0, ""); !errors.Is(err, appmediarequest.ErrRequestClosed) {
			t.Fatalf("later: %v", err)
		}
		if got := e.auditedFor("plg-radarr"); len(got) != 1 || got[0] != e.ho(r.ID)+" (closed)" {
			t.Fatalf("audited %v", got)
		}
	})
	t.Run("deleted", func(t *testing.T) {
		e := newFulfillEnv(t, false)
		e.designate("plg-radarr")
		r := handed(t, e, "1")
		if err := e.repo.Delete(ctx, r.ID); err != nil {
			t.Fatal(err)
		}
		// The SQL row goes with the request (ON DELETE CASCADE): the fake
		// drops it the same way.
		ho := e.ho(r.ID)
		e.store.Drop(r.ID)
		if err := e.f.UpdateStatus(ctx, "plg-radarr", ho, "queued", 0, ""); !errors.Is(err, appmediarequest.ErrNotEntrusted) {
			t.Fatalf("deleted: %v", err)
		}
		if got := e.auditedFor("plg-radarr"); len(got) != 1 || got[0] != ho+" (not_entrusted)" {
			t.Fatalf("audited %v", got)
		}
	})
	t.Run("no longer designated", func(t *testing.T) {
		for _, next := range []string{"plg-other", ""} {
			e := newFulfillEnv(t, false)
			e.designate("plg-radarr")
			r := handed(t, e, "1")
			e.designate(next)
			if err := e.f.UpdateStatus(ctx, "plg-radarr", e.ho(r.ID), "downloading", 10, ""); !errors.Is(err, appmediarequest.ErrNotEntrusted) {
				t.Fatalf("designated %q: %v", next, err)
			}
			if got := e.auditedFor("plg-radarr"); len(got) != 1 || got[0] != e.ho(r.ID)+" (not_designated)" {
				t.Fatalf("designated %q: audited %v", next, got)
			}
			if row := e.store.Row(r.ID); row.ProgressStatus != "" {
				t.Fatalf("the refused report was written: %+v", row)
			}
		}
	})
}

// requested_by is an opaque reference, never the name nor the user id: the
// same for one user and one plugin, another for another plugin or user, so
// two plugins cannot match who asked.
func TestFulfiller_RequestedByIsAnOpaqueReferencePerPlugin(t *testing.T) {
	ctx := context.Background()
	e := newFulfillEnv(t, false)
	// A user id shaped like a real one: its dashes and letters cannot turn
	// up by chance in a hex digest, so finding it there means it leaked.
	const userID = "usr-7c9e6679-7425-40de-944b-e07fc1f90ae7"
	e.user = userID
	e.designate("plg-radarr")
	r1 := e.create(mediarequest.MediaTypeMovie, "603")
	e.answer(r1.ID, mediarequest.StatusApproved)
	r2 := e.create(mediarequest.MediaTypeMovie, "604")
	e.answer(r2.ID, mediarequest.StatusApproved)
	e.f.RunDue(ctx)
	got := e.asked()
	if len(got) != 2 {
		t.Fatalf("calls %d", len(got))
	}
	ref1, _ := got[0].payload["requested_by"].(string)
	ref2, _ := got[1].payload["requested_by"].(string)
	if ref1 == "" || ref1 != ref2 {
		t.Fatalf("not stable for one user and one plugin: %q %q", ref1, ref2)
	}
	// Exactly the HMAC under the server key, computed here on its own.
	key, err := e.store.RequesterRefKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("requested_by\x00plg-radarr\x00" + userID))
	if want := "usr-" + hex.EncodeToString(mac.Sum(nil)[:16]); ref1 != want {
		t.Fatalf("reference %q, want the HMAC %q", ref1, want)
	}
	// Neither the user id, nor a piece of it, nor the profile leaves.
	for _, leak := range []string{userID, strings.TrimPrefix(userID, "usr-"), "7c9e6679", "e07fc1f90ae7", "pro-1"} {
		if strings.Contains(ref1, leak) {
			t.Fatalf("reference %q carries %q", ref1, leak)
		}
	}
	for _, p := range got {
		if b, _ := json.Marshal(p.payload); strings.Contains(string(b), userID) || strings.Contains(string(b), "7c9e6679") {
			t.Fatalf("the user id was sent: %s", b)
		}
	}
	again, err := e.f.RequesterRef(ctx, "plg-radarr", userID)
	if err != nil || again != ref1 {
		t.Fatalf("RequesterRef %q %v, sent %q", again, err, ref1)
	}
	other, _ := e.f.RequesterRef(ctx, "plg-other", userID)
	if other == ref1 {
		t.Fatal("two plugins receive the same reference for one user")
	}
	otherUser, _ := e.f.RequesterRef(ctx, "plg-radarr", "usr-0f8fad5b-d9cb-469f-a165-70867728950e")
	if otherUser == ref1 {
		t.Fatal("two users share a reference")
	}
}

// A request the plugin reported failed can be sent again; the resend is a
// new hand-over, and a report on the old one is refused and audited.
func TestFulfiller_FailedRequestSentAgainAsANewHandOver(t *testing.T) {
	ctx := context.Background()
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	r := e.create(mediarequest.MediaTypeMovie, "603")
	e.answer(r.ID, mediarequest.StatusApproved)
	e.f.RunDue(ctx)
	first := e.ho(r.ID)
	if first != r.ID+".1" || e.asked()[0].payload["request_id"] != first {
		t.Fatalf("first hand-over %q, sent %v", first, e.asked()[0].payload["request_id"])
	}
	if err := e.f.UpdateStatus(ctx, "plg-radarr", first, "failed", 0, "no release found"); err != nil {
		t.Fatal(err)
	}
	if err := e.f.Resend(ctx, r.ID); err != nil {
		t.Fatalf("resend of a failed request: %v", err)
	}
	e.f.RunDue(ctx)
	got := e.asked()
	if len(got) != 2 || got[1].payload["request_id"] != r.ID+".2" {
		t.Fatalf("second hand-over: %+v", got)
	}
	row := e.store.Row(r.ID)
	if row.State != mediarequest.FulfillAccepted || row.ProgressStatus != "" || row.Generation != 2 {
		t.Fatalf("row %+v", row)
	}
	// The old hand-over is over: refused and audited.
	if err := e.f.UpdateStatus(ctx, "plg-radarr", first, "downloading", 50, ""); !errors.Is(err, appmediarequest.ErrRequestClosed) {
		t.Fatalf("report on the old hand-over: %v", err)
	}
	if got := e.auditedFor("plg-radarr"); len(got) != 1 || got[0] != first+" (superseded)" {
		t.Fatalf("audited %v", got)
	}
	// The new one is the plugin's.
	if err := e.f.UpdateStatus(ctx, "plg-radarr", r.ID+".2", "downloading", 50, ""); err != nil {
		t.Fatalf("report on the new hand-over: %v", err)
	}
	// A hand-over id that was never given, or not of this form, is not entrusted.
	for _, bad := range []string{r.ID + ".3", r.ID, r.ID + ".0", r.ID + ".01", r.ID + ".x"} {
		if err := e.f.UpdateStatus(ctx, "plg-radarr", bad, "queued", 0, ""); !errors.Is(err, appmediarequest.ErrNotEntrusted) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// Taken and still going: nothing to send again.
	if err := e.f.Resend(ctx, r.ID); !errors.Is(err, mediarequest.ErrNotResendable) {
		t.Fatalf("resend of a request in progress: %v", err)
	}
}

// A music request stored with a film's id (tmdb:123, before the rule held at
// creation) reaches the plugin with no id at all, and its answer event carries
// none either: the plugin never looks up an album under a film's id.
func TestFulfiller_StoredMusicRequestWithAFilmIDHandsOverNoID(t *testing.T) {
	e := newFulfillEnv(t, false)
	e.designate("plg-radarr")
	ctx := context.Background()
	if err := e.repo.Create(ctx, &mediarequest.Request{ID: "req-old", ProfileID: "pro-1", UserID: "usr-1",
		MediaType: mediarequest.MediaTypeMusic, Provider: "tmdb", ProviderID: "123", Title: "Album",
		Status: mediarequest.StatusPending, CreatedAt: e.now, UpdatedAt: e.now}); err != nil {
		t.Fatal(err)
	}
	e.answer("req-old", mediarequest.StatusApproved)
	e.f.RunDue(ctx)

	for _, ev := range e.bus.PublishedEvents() {
		if a, ok := ev.(mediarequest.RequestAnswered); ok && (a.Provider != "" || a.ProviderID != "") {
			t.Fatalf("answer event carries %s:%s", a.Provider, a.ProviderID)
		}
	}
	got := e.asked()
	if len(got) != 1 {
		t.Fatalf("asks %+v", got)
	}
	if ids, _ := got[0].payload["provider_ids"].(map[string]any); len(ids) != 0 {
		t.Fatalf("an album handed over under %v", ids)
	}
}
