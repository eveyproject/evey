package mediarequest

// fulfiller.go - handing approved requests to the plugin the administrator
// designated (capability request.fulfiller).
//
// The core sends the plugin the event "request.fulfill" (payload_json) and
// reads the typed answer EventResponse.request_fulfill, else result_json
// {"accepted", "external_ref", "message"}. Payload:
//
//	{"request_id": "<request id>.<generation>", "media_type": "movie"|"series"|"music",
//	 "provider_ids": {"tmdb", "tvdb", "imdb", "musicbrainz"} (the ids known), "title",
//	 "year" (absent when unknown), "seasons": [1, 2, ...] (series, when known),
//	 "requested_by": an opaque reference to the requester (RequesterRef)}
//
// Only an approved request reaches the plugin, and only the plugin
// designated when it is handed over: both are checked again right before
// the call. A call that may have reached the plugin and brought nothing back
// is never made again on its own; the request waits, uncertain, for the
// administrator. The plugin then reports with UpdateRequestStatus, on the
// requests entrusted to it alone.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/eveyproject/evey/internal/domain/activity"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// FulfillEvent is the event the designated plugin answers.
const FulfillEvent = "request.fulfill"

// Refusals of the fulfiller.
var (
	ErrFulfillerDemo      = errors.New("request plugins are locked on a demo instance")
	ErrNotFulfiller       = errors.New("plugin does not take media requests")
	ErrNotEntrusted       = errors.New("request not entrusted to this plugin")
	ErrRequestClosed      = errors.New("request no longer waits for its title")
	ErrInvalidProgress    = errors.New("invalid request status")
	ErrNoFulfiller        = errors.New("no plugin takes the media requests")
	ErrRequestNotApproved = errors.New("only an approved request is handed to a plugin")
)

const (
	fulfillAskTimeout = 30 * time.Second
	// fulfillGiveUp: a request the plugin could not be reached for during a
	// day fails; the administrator can send it again.
	fulfillGiveUp  = 24 * time.Hour
	fulfillTick    = 30 * time.Second
	fulfillBatch   = 20
	auditWindow    = time.Minute
	auditMaxListed = 20
)

// FulfillPluginWaker resumes a plugin the low-memory profile suspended.
type FulfillPluginWaker interface {
	EnsureStarted(ctx context.Context, pluginID string)
	Touch(pluginID string)
}

// FulfillExternalIDs fills in what TMDB knows of a title.
type FulfillExternalIDs interface {
	ExternalIDs(ctx context.Context, tmdbID string, mediaType mediarequest.MediaType) (imdb, tvdb string, seasons []int, err error)
}

// FulfillAudit writes the audit log.
type FulfillAudit interface {
	CreateAuditEntry(ctx context.Context, entry *activity.AuditLogEntry) error
}

// FulfillerDeps are the fulfiller's collaborators; Waker, External, Users
// and Audit may be nil.
type FulfillerDeps struct {
	Requests mediarequest.Repository
	Store    mediarequest.FulfillmentRepository
	Setting  mediarequest.FulfillerSetting
	Plugins  plugin.PluginRepository
	Runner   plugin.PluginRunner
	Waker    FulfillPluginWaker
	External FulfillExternalIDs
	Audit    FulfillAudit
	Demo     bool
	Log      *slog.Logger
}

// Fulfiller hands approved requests to the designated plugin.
type Fulfiller struct {
	d       FulfillerDeps
	now     func() time.Time
	timeout time.Duration
	kickCh  chan struct{}

	auditMu sync.Mutex
	audits  map[string]*auditBucket
}

// auditBucket counts a plugin's refusals after the first, in its minute.
type auditBucket struct {
	since time.Time
	count int
	ids   []string
}

func NewFulfiller(d FulfillerDeps) *Fulfiller {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Fulfiller{d: d, now: time.Now, timeout: fulfillAskTimeout, kickCh: make(chan struct{}, 1), audits: map[string]*auditBucket{}}
}

// SetWaker sets the low-memory profile's waker, wire-time only.
func (f *Fulfiller) SetWaker(w FulfillPluginWaker) { f.d.Waker = w }

// Start recovers the hand-overs a stopped server left out, subscribes to the
// request events and runs the sender until ctx ends.
func (f *Fulfiller) Start(ctx context.Context, bus shared.EventBus) {
	f.Recover(ctx)
	f.Subscribe(bus)
	go f.loop(ctx)
}

// Recover marks uncertain the hand-overs a stopped server left in flight:
// they may have reached the plugin, so none is sent again on its own.
func (f *Fulfiller) Recover(ctx context.Context) {
	if ids, err := f.d.Store.RecoverSending(ctx, "the server stopped while this request was being handed to the plugin: it may have reached it", f.now()); err != nil {
		f.d.Log.Warn("request fulfiller: recover hand-overs failed", "err", err)
	} else if len(ids) > 0 {
		f.d.Log.Warn("request fulfiller: hand-overs left uncertain by the last stop", "requests", ids)
	}
}

// Subscribe follows the approvals and the arrivals.
func (f *Fulfiller) Subscribe(bus shared.EventBus) {
	bus.Subscribe("media.request.answered", f.onAnswered)
	bus.Subscribe("media.request.available", f.onAvailable)
}

func (f *Fulfiller) kick() {
	select {
	case f.kickCh <- struct{}{}:
	default:
	}
}

func (f *Fulfiller) loop(ctx context.Context) {
	t := time.NewTicker(fulfillTick)
	defer t.Stop()
	for {
		f.RunDue(ctx)
		f.flushAudits(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-f.kickCh:
		}
	}
}

// eligible returns the plugin when it may take requests.
func (f *Fulfiller) eligible(ctx context.Context, pluginID string) (*plugin.Plugin, error) {
	p, err := f.d.Plugins.GetByID(ctx, pluginID)
	if err != nil || p == nil {
		return nil, ErrNotFulfiller
	}
	if p.IsTheme() || !slices.Contains(p.Capabilities, plugin.CapabilityRequestFulfiller) {
		return nil, ErrNotFulfiller
	}
	return p, nil
}

func (f *Fulfiller) onAnswered(ctx context.Context, ev shared.Event) {
	e, ok := ev.(mediarequest.RequestAnswered)
	if !ok || e.Status != mediarequest.StatusApproved || f.d.Demo {
		return
	}
	pluginID, err := f.d.Setting.FulfillerPluginID(ctx)
	if err != nil || pluginID == "" {
		return
	}
	if _, eerr := f.eligible(ctx, pluginID); eerr != nil {
		f.d.Log.Warn("request fulfiller: the designated plugin does not take requests", "plugin", pluginID)
		return
	}
	req, err := f.d.Requests.GetByID(ctx, e.RequestID)
	if err != nil || !handedOver(req.MediaType) {
		return
	}
	if _, err := f.d.Store.Entrust(ctx, e.RequestID, pluginID, f.now()); err != nil {
		f.d.Log.Warn("request fulfiller: entrust failed", "request", e.RequestID, "err", err)
		return
	}
	f.kick()
}

func (f *Fulfiller) onAvailable(ctx context.Context, ev shared.Event) {
	e, ok := ev.(mediarequest.RequestAvailable)
	if !ok {
		return
	}
	if err := f.d.Store.MarkDone(ctx, e.RequestID, f.now()); err != nil {
		f.d.Log.Warn("request fulfiller: close hand-over failed", "request", e.RequestID, "err", err)
	}
}

// handedOver: every kind of request, movies, series and music.
func handedOver(mt mediarequest.MediaType) bool {
	return mt.IsValid()
}

// RunDue hands over the pending requests that are due.
func (f *Fulfiller) RunDue(ctx context.Context) {
	due, err := f.d.Store.Due(ctx, f.now(), fulfillBatch)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			f.d.Log.Warn("request fulfiller: list due hand-overs failed", "err", err)
		}
		return
	}
	for _, row := range due {
		if ctx.Err() != nil {
			return
		}
		f.send(ctx, row)
	}
}

func (f *Fulfiller) cancel(ctx context.Context, row *mediarequest.Fulfillment, state mediarequest.FulfillmentState, reason string) {
	if _, err := f.d.Store.Cancel(ctx, row.RequestID, state, reason, f.now()); err != nil {
		f.d.Log.Warn("request fulfiller: cancel failed", "request", row.RequestID, "err", err)
	}
}

// send hands one request over: the request approved and the plugin still
// the designated one, checked right before the call.
func (f *Fulfiller) send(ctx context.Context, row *mediarequest.Fulfillment) {
	ctx, span := tracing.StartSpan(ctx, "app.mediarequest.Fulfill")
	defer span.End()
	if f.d.Demo {
		f.cancel(ctx, row, mediarequest.FulfillCancelled, "request plugins are locked on a demo instance")
		return
	}
	req, err := f.d.Requests.GetByID(ctx, row.RequestID)
	if err != nil {
		if errors.Is(err, mediarequest.ErrNotFound) {
			f.cancel(ctx, row, mediarequest.FulfillCancelled, "the request is gone")
		}
		return
	}
	if req.Status != mediarequest.StatusApproved {
		f.cancel(ctx, row, mediarequest.FulfillCancelled, "the request was no longer approved")
		return
	}
	designated, err := f.d.Setting.FulfillerPluginID(ctx)
	if err != nil {
		return
	}
	if designated != row.PluginID {
		f.cancel(ctx, row, mediarequest.FulfillCancelled, "the plugin was no longer the one designated")
		return
	}
	p, err := f.eligible(ctx, row.PluginID)
	if err != nil {
		f.cancel(ctx, row, mediarequest.FulfillFailed, "the plugin no longer takes requests")
		return
	}
	if !p.Enabled {
		f.cancel(ctx, row, mediarequest.FulfillFailed, "the plugin is disabled")
		return
	}
	payload, err := f.payload(ctx, row, req)
	if err != nil {
		f.d.Log.Warn("request fulfiller: build the request for the plugin failed", "request", row.RequestID, "err", err)
		return
	}
	claimed, err := f.d.Store.Claim(ctx, row.RequestID, f.now())
	if err != nil || !claimed {
		return
	}
	if f.d.Waker != nil {
		f.d.Waker.EnsureStarted(ctx, p.ID)
		f.d.Waker.Touch(p.ID)
	}
	answer, askErr := f.d.Runner.Ask(ctx, p.ID, FulfillEvent, payload, f.timeout)
	out := f.outcome(row, answer, askErr)
	// Written even when ctx ended: the call happened.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := f.d.Store.Settle(wctx, row.RequestID, out, f.now()); err != nil {
		f.d.Log.Warn("request fulfiller: store outcome failed", "request", row.RequestID, "err", err)
	}
	f.d.Log.Info("request handed to plugin", "request", row.RequestID, "plugin", p.ID, "state", out.State)
}

// outcome reads the call: an event that never left the host is tried again
// later, any other error may have reached the plugin.
func (f *Fulfiller) outcome(row *mediarequest.Fulfillment, a plugin.Answer, err error) mediarequest.SettleOutcome {
	if err != nil {
		if errors.Is(err, plugin.ErrNotDelivered) {
			if f.now().Sub(row.CreatedAt) >= fulfillGiveUp {
				return mediarequest.SettleOutcome{State: mediarequest.FulfillFailed, Error: "the plugin could not be reached for a day"}
			}
			next := f.now().Add(retryDelay(row.Attempts + 1))
			return mediarequest.SettleOutcome{State: mediarequest.FulfillPending, Error: "the plugin was not running", NextAttemptAt: &next}
		}
		msg := "no answer from the plugin: it may have taken the request"
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "DeadlineExceeded") {
			msg = "the plugin did not answer in time: it may have taken the request"
		}
		return mediarequest.SettleOutcome{State: mediarequest.FulfillUncertain, Error: msg}
	}
	if !a.Handled {
		return mediarequest.SettleOutcome{State: mediarequest.FulfillRefused, Error: "the plugin did not take the request"}
	}
	var accepted bool
	var ref, msg string
	switch {
	case a.RequestFulfill != nil:
		accepted, ref, msg = a.RequestFulfill.Accepted, a.RequestFulfill.ExternalRef, a.RequestFulfill.Message
	case a.JSON != nil:
		accepted, _ = a.JSON["accepted"].(bool)
		ref, _ = a.JSON["external_ref"].(string)
		msg, _ = a.JSON["message"].(string)
	}
	out := mediarequest.SettleOutcome{
		State:         mediarequest.FulfillRefused,
		ExternalRef:   PlainText(ref, mediarequest.MaxExternalRefRunes),
		AnswerMessage: PlainText(msg, mediarequest.MaxFulfillMessageRunes),
	}
	if accepted {
		out.State = mediarequest.FulfillAccepted
	}
	return out
}

// retryDelay grows from 30 s to 30 min between attempts to reach a plugin
// that is not running.
func retryDelay(attempt int) time.Duration {
	d := 30 * time.Second
	for i := 1; i < attempt && d < 30*time.Minute; i++ {
		d *= 2
	}
	return min(d, 30*time.Minute)
}

// payload is the request as the plugin reads it: these fields and nothing
// else of the request, its requester or the other requests.
func (f *Fulfiller) payload(ctx context.Context, row *mediarequest.Fulfillment, r *mediarequest.Request) (map[string]any, error) {
	mediaType := "movie"
	switch r.MediaType {
	case mediarequest.MediaTypeTV:
		mediaType = "series"
	case mediarequest.MediaTypeMusic:
		mediaType = "music"
	}
	ids := map[string]any{}
	var seasons []any
	switch r.Provider {
	case "tmdb":
		if !allDigits(r.ProviderID) {
			break
		}
		ids["tmdb"] = r.ProviderID
		if f.d.External != nil {
			imdb, tvdb, ss, err := f.d.External.ExternalIDs(ctx, r.ProviderID, r.MediaType)
			if err != nil {
				f.d.Log.Warn("request fulfiller: external ids lookup failed", "request", r.ID, "err", err)
			}
			if imdb != "" {
				ids["imdb"] = imdb
			}
			if tvdb != "" {
				ids["tvdb"] = tvdb
			}
			if r.MediaType == mediarequest.MediaTypeTV {
				for _, s := range ss {
					seasons = append(seasons, float64(s))
				}
			}
		}
	case "imdb":
		if strings.HasPrefix(r.ProviderID, "tt") && allDigits(r.ProviderID[2:]) {
			ids["imdb"] = r.ProviderID
		}
	case "musicbrainz":
		if mediarequest.IsMusicBrainzID(r.ProviderID) {
			ids["musicbrainz"] = r.ProviderID
		}
	}
	p := map[string]any{
		"request_id":   row.HandoverID(),
		"media_type":   mediaType,
		"provider_ids": ids,
		"title":        r.Title,
	}
	if r.Year != nil && *r.Year > 0 {
		p["year"] = float64(*r.Year)
	}
	if len(seasons) > 0 {
		p["seasons"] = seasons
	}
	ref, err := f.RequesterRef(ctx, row.PluginID, r.UserID)
	if err != nil {
		return nil, err
	}
	p["requested_by"] = ref
	return p, nil
}

// RequesterRef is the requester as a plugin reads it: an opaque reference,
// the same for every request of one user to one plugin, so the plugin can
// group them, and another for another plugin, so two plugins cannot match
// their references. Neither the name nor the user id leaves the server.
// HMAC-SHA256 under the server's key (FulfillerSetting.RequesterRefKey).
func (f *Fulfiller) RequesterRef(ctx context.Context, pluginID, userID string) (string, error) {
	key, err := f.d.Setting.RequesterRefKey(ctx)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("requested_by\x00" + pluginID + "\x00" + userID))
	return "usr-" + hex.EncodeToString(mac.Sum(nil)[:16]), nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// PlainText trims s, drops its control and format characters (a line break
// becomes a space) and cuts it to n runes: what a plugin writes is shown as
// text, on one line.
func PlainText(s string, n int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteRune(' ')
		case r == utf8.RuneError, unicode.IsControl(r), unicode.Is(unicode.Cf, r):
		default:
			b.WriteRune(r)
		}
	}
	return truncateRunes(strings.TrimSpace(b.String()), n)
}

// UpdateStatus is a plugin's report on a request (UpdateRequestStatus). A
// request id not entrusted to the plugin is refused and audited.
func (f *Fulfiller) UpdateStatus(ctx context.Context, pluginID, requestID, status string, percent int, message string) error {
	ctx, span := tracing.StartSpan(ctx, "app.mediarequest.UpdateStatus")
	defer span.End()
	if f.d.Demo {
		return ErrFulfillerDemo
	}
	if _, err := f.eligible(ctx, pluginID); err != nil {
		return ErrNotFulfiller
	}
	st := mediarequest.ProgressStatus(status)
	if !st.IsValid() {
		return ErrInvalidProgress
	}
	if percent < 0 || percent > 100 {
		return ErrInvalidProgress
	}
	if requestID == "" || len(requestID) > mediarequest.MaxRequestIDBytes || !utf8.ValidString(requestID) {
		f.auditRefused(ctx, pluginID, requestID, refusedNotEntrusted)
		return ErrNotEntrusted
	}
	// A plugin no longer designated keeps no say on the requests it was
	// handed: the administrator replaced it.
	designated, err := f.d.Setting.FulfillerPluginID(ctx)
	if err != nil {
		return err
	}
	if designated != pluginID {
		f.auditRefused(ctx, pluginID, requestID, refusedNotDesignated)
		return ErrNotEntrusted
	}
	reqID, generation, ok := mediarequest.ParseHandoverID(requestID)
	if !ok {
		f.auditRefused(ctx, pluginID, requestID, refusedNotEntrusted)
		return ErrNotEntrusted
	}
	res, err := f.d.Store.SetProgress(ctx, reqID, generation, pluginID, mediarequest.Progress{
		Status: st, Percent: percent, Message: PlainText(message, mediarequest.MaxFulfillMessageRunes), At: f.now(),
	})
	if err != nil {
		return err
	}
	switch res {
	case mediarequest.ProgressNotEntrusted:
		f.auditRefused(ctx, pluginID, requestID, refusedNotEntrusted)
		return ErrNotEntrusted
	case mediarequest.ProgressClosed:
		f.auditRefused(ctx, pluginID, requestID, refusedClosed)
		return ErrRequestClosed
	case mediarequest.ProgressSuperseded:
		f.auditRefused(ctx, pluginID, requestID, refusedSuperseded)
		return ErrRequestClosed
	}
	return nil
}

// Why a plugin's report was refused, as the audit log names it.
const (
	refusedNotEntrusted  = "not_entrusted"  // unknown id, another plugin's, or the request was deleted
	refusedNotDesignated = "not_designated" // the plugin is no longer the designated one
	refusedClosed        = "closed"         // imported or failed already reported, no longer approved, or the hand-over ended
	refusedSuperseded    = "superseded"     // a hand-over the administrator replaced by sending the request again
)

// auditRefused writes a refused report to the audit log. The first refusal
// of a plugin in a minute is written at once; the ones after it in that
// minute are counted and written as one entry when the minute is over
// (flushAudits), naming the first ids tried. A plugin trying ids in a loop
// is seen without flooding the log.
func (f *Fulfiller) auditRefused(ctx context.Context, pluginID, requestID, reason string) {
	f.d.Log.Warn("plugin report on a request refused", "plugin", pluginID, "request", PlainText(requestID, 80), "reason", reason)
	if f.d.Audit == nil {
		return
	}
	f.flushAudits(ctx)
	now := f.now()
	id := PlainText(requestID, 80) + " (" + reason + ")"
	f.auditMu.Lock()
	b := f.audits[pluginID]
	if b == nil {
		f.audits[pluginID] = &auditBucket{since: now}
		f.auditMu.Unlock()
		f.writeAudit(ctx, pluginID, []string{id}, 1)
		return
	}
	b.count++
	if len(b.ids) < auditMaxListed {
		b.ids = append(b.ids, id)
	}
	f.auditMu.Unlock()
}

// flushAudits writes the count of the refusals that followed a plugin's
// first one, once its minute is over.
func (f *Fulfiller) flushAudits(ctx context.Context) {
	if f.d.Audit == nil {
		return
	}
	now := f.now()
	type pending struct {
		plugin string
		ids    []string
		count  int
	}
	var out []pending
	f.auditMu.Lock()
	for id, b := range f.audits {
		if now.Sub(b.since) < auditWindow {
			continue
		}
		if b.count > 0 {
			out = append(out, pending{id, b.ids, b.count})
		}
		delete(f.audits, id)
	}
	f.auditMu.Unlock()
	for _, p := range out {
		f.writeAudit(ctx, p.plugin, p.ids, p.count)
	}
}

func (f *Fulfiller) writeAudit(ctx context.Context, pluginID string, ids []string, count int) {
	pid := pluginID
	entry := &activity.AuditLogEntry{
		Action:       "plugin_request_status_refused",
		ResourceType: "plugin",
		ResourceID:   &pid,
		Details: map[string]any{
			"request_ids": ids,
			"refused":     count,
			"reason":      "report refused: each request id is followed by why",
		},
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := f.d.Audit.CreateAuditEntry(wctx, entry); err != nil {
		f.d.Log.Warn("request fulfiller: audit failed", "plugin", pluginID, "err", err)
	}
}

// FulfillerCandidate is a plugin the administrator may designate.
type FulfillerCandidate struct {
	ID      string
	Name    string
	Enabled bool
	Running bool
}

// FulfillerSettings is the administrator's view: the designated plugin and
// the plugins that could be.
type FulfillerSettings struct {
	PluginID   string
	Candidates []FulfillerCandidate
	Demo       bool
}

// Settings reads the designation and the candidates.
func (f *Fulfiller) Settings(ctx context.Context) (FulfillerSettings, error) {
	id, err := f.d.Setting.FulfillerPluginID(ctx)
	if err != nil {
		return FulfillerSettings{}, err
	}
	all, err := f.d.Plugins.List(ctx)
	if err != nil {
		return FulfillerSettings{}, err
	}
	out := FulfillerSettings{PluginID: id, Demo: f.d.Demo}
	for _, p := range all {
		if p.IsTheme() || !slices.Contains(p.Capabilities, plugin.CapabilityRequestFulfiller) {
			continue
		}
		out.Candidates = append(out.Candidates, FulfillerCandidate{ID: p.ID, Name: displayName(p), Enabled: p.Enabled, Running: p.Status == plugin.Running})
	}
	slices.SortFunc(out.Candidates, func(a, b FulfillerCandidate) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// SetPlugin designates the plugin that takes the approved requests; empty
// designates none. Requests approved before are not handed over.
func (f *Fulfiller) SetPlugin(ctx context.Context, pluginID string) error {
	if f.d.Demo {
		return ErrFulfillerDemo
	}
	if pluginID != "" {
		if _, err := f.eligible(ctx, pluginID); err != nil {
			return err
		}
	}
	return f.d.Setting.SetFulfillerPluginID(ctx, pluginID)
}

// Resend hands a request over again, to the plugin designated now: after an
// uncertain end, a refusal, a failure or a cancellation. The administrator's
// call alone.
func (f *Fulfiller) Resend(ctx context.Context, requestID string) error {
	if f.d.Demo {
		return ErrFulfillerDemo
	}
	req, err := f.d.Requests.GetByID(ctx, requestID)
	if err != nil {
		return err
	}
	if req.Status != mediarequest.StatusApproved || !handedOver(req.MediaType) {
		return ErrRequestNotApproved
	}
	pluginID, err := f.d.Setting.FulfillerPluginID(ctx)
	if err != nil {
		return err
	}
	if pluginID == "" {
		return ErrNoFulfiller
	}
	if _, eerr := f.eligible(ctx, pluginID); eerr != nil {
		return eerr
	}
	ok, err := f.d.Store.Rearm(ctx, requestID, pluginID, f.now())
	if err != nil {
		return err
	}
	if !ok {
		// Never handed over (designated after its approval): a first hand-over.
		if _, gerr := f.d.Store.Get(ctx, requestID); errors.Is(gerr, mediarequest.ErrFulfillmentNotFound) {
			if _, err := f.d.Store.Entrust(ctx, requestID, pluginID, f.now()); err != nil {
				return err
			}
			f.kick()
			return nil
		}
		return mediarequest.ErrNotResendable
	}
	f.kick()
	return nil
}

// Confirm records the administrator's word that an uncertain hand-over
// reached the tool.
func (f *Fulfiller) Confirm(ctx context.Context, requestID string) error {
	if f.d.Demo {
		return ErrFulfillerDemo
	}
	ok, err := f.d.Store.Confirm(ctx, requestID, f.now())
	if err != nil {
		return err
	}
	if !ok {
		return mediarequest.ErrNotUncertain
	}
	return nil
}

// Fulfillments returns the hand-overs of those requests.
func (f *Fulfiller) Fulfillments(ctx context.Context, requestIDs []string) map[string]*mediarequest.Fulfillment {
	m, err := f.d.Store.ByRequestIDs(ctx, requestIDs)
	if err != nil {
		f.d.Log.Warn("request fulfiller: read hand-overs failed", "err", err)
		return nil
	}
	return m
}

// PluginName names a plugin for the administrator's view; the id when it is
// gone.
func (f *Fulfiller) PluginName(ctx context.Context, pluginID string) string {
	p, err := f.d.Plugins.GetByID(ctx, pluginID)
	if err != nil || p == nil {
		return pluginID
	}
	return displayName(p)
}

// displayName is the plugin's English display name, else its name.
func displayName(p *plugin.Plugin) string {
	if dn := strings.TrimSpace(p.DisplayName["en"]); dn != "" {
		return dn
	}
	return p.Name
}
