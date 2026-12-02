package mediarequest

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// FulfillmentState is where the hand-over of an approved request to the
// designated plugin stands.
type FulfillmentState string

const (
	// FulfillPending: to hand over, at NextAttemptAt.
	FulfillPending FulfillmentState = "pending"
	// FulfillSending: handed over, no answer yet.
	FulfillSending FulfillmentState = "sending"
	// FulfillAccepted / FulfillRefused: the plugin's answer.
	FulfillAccepted FulfillmentState = "accepted"
	FulfillRefused  FulfillmentState = "refused"
	// FulfillUncertain: the call may have reached the plugin and nothing came
	// back. Never handed over again on its own: the administrator decides.
	FulfillUncertain FulfillmentState = "uncertain"
	// FulfillFailed: never reached the plugin.
	FulfillFailed FulfillmentState = "failed"
	// FulfillCancelled: before the hand-over, the request was no longer
	// approved or the plugin no longer designated.
	FulfillCancelled FulfillmentState = "cancelled"
	// FulfillDone: the title arrived in the library.
	FulfillDone FulfillmentState = "done"
)

// Resendable are the states the administrator may hand over again.
var Resendable = []FulfillmentState{FulfillUncertain, FulfillRefused, FulfillFailed, FulfillCancelled}

// CanResend: the administrator may hand the request over again from this
// state, or after the plugin reported it failed in its tool.
func (f *Fulfillment) CanResend() bool {
	return slices.Contains(Resendable, f.State) || (f.State == FulfillAccepted && f.ProgressStatus == ProgressFailed)
}

// ProgressStatus is what the plugin reports of a request in its tool. The
// list is closed: "available" is the core's alone, after a library scan.
type ProgressStatus string

const (
	ProgressQueued      ProgressStatus = "queued"
	ProgressSearching   ProgressStatus = "searching"
	ProgressDownloading ProgressStatus = "downloading"
	ProgressImported    ProgressStatus = "imported"
	ProgressFailed      ProgressStatus = "failed"
)

// IsValid reports a status a plugin may report.
func (s ProgressStatus) IsValid() bool {
	switch s {
	case ProgressQueued, ProgressSearching, ProgressDownloading, ProgressImported, ProgressFailed:
		return true
	}
	return false
}

// Bounds of what a plugin writes on a request; texts are plain, their
// control characters dropped.
const (
	MaxFulfillMessageRunes = 500
	MaxExternalRefRunes    = 200
	MaxRequestIDBytes      = 64
)

// Fulfillment is one approved request entrusted to a plugin.
type Fulfillment struct {
	RequestID string
	// Generation counts the hand-overs of the request: each one (a first
	// approval, a resend, an approval after the title arrived and left)
	// gets the next. The plugin knows a hand-over by HandoverID, so a report
	// on an earlier one never lands on the current one.
	Generation int
	// PluginID is the plugin the request was entrusted to, the only one
	// that may report on it.
	PluginID      string
	State         FulfillmentState
	Attempts      int
	NextAttemptAt *time.Time
	ExternalRef   string
	AnswerMessage string
	// Error is why the hand-over failed or is uncertain; the core's words.
	Error           string
	ProgressStatus  ProgressStatus
	Progress        int
	ProgressMessage string
	ProgressAt      *time.Time
	SentAt          *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// HandoverID is what the plugin receives as request_id: the request and the
// hand-over it was given in ("req-<hex>.2"). A resend hands a new one over.
func (f *Fulfillment) HandoverID() string {
	return f.RequestID + "." + strconv.Itoa(f.Generation)
}

// ParseHandoverID reads a request_id a plugin reports on; false when it is
// not one the host hands out.
func ParseHandoverID(s string) (requestID string, generation int, ok bool) {
	i := strings.LastIndexByte(s, '.')
	if i <= 0 || i == len(s)-1 {
		return "", 0, false
	}
	n, err := strconv.Atoi(s[i+1:])
	if err != nil || n < 1 || strconv.Itoa(n) != s[i+1:] {
		return "", 0, false
	}
	return s[:i], n, true
}

// Progress is one report of the plugin (UpdateRequestStatus).
type Progress struct {
	Status  ProgressStatus
	Percent int
	Message string
	At      time.Time
}

// ProgressWrite is what a plugin's report did.
type ProgressWrite int

const (
	// ProgressWritten: stored.
	ProgressWritten ProgressWrite = iota
	// ProgressNotEntrusted: no request of that id was entrusted to the
	// plugin (unknown, or another plugin's).
	ProgressNotEntrusted
	// ProgressClosed: the plugin's request, but no longer waiting for its
	// title: arrived, no longer approved, never handed over, or the plugin
	// already gave its final report (imported or failed).
	ProgressClosed
	// ProgressSuperseded: a hand-over of the plugin's that the
	// administrator replaced by sending the request again.
	ProgressSuperseded
)

// Errors of the hand-over.
var (
	ErrFulfillmentNotFound = errors.New("no hand-over for this request")
	ErrNotResendable       = errors.New("this hand-over cannot be sent again")
	ErrNotUncertain        = errors.New("only an uncertain hand-over can be confirmed")
)

// SettleOutcome is how a claimed hand-over ended.
type SettleOutcome struct {
	State         FulfillmentState
	ExternalRef   string
	AnswerMessage string
	Error         string
	// NextAttemptAt is set with FulfillPending (not delivered, tried again).
	NextAttemptAt *time.Time
}

// FulfillmentRepository stores the hand-overs. Every transition is a
// conditional write: the row moves only from the states named.
type FulfillmentRepository interface {
	// Entrust arms the hand-over of an approved request to pluginID, due
	// now. A request already pending, sending, accepted or uncertain is left
	// as it is (false); a refused, failed, cancelled or done one is armed
	// again for pluginID, its earlier answer and reports cleared.
	Entrust(ctx context.Context, requestID, pluginID string, at time.Time) (bool, error)
	Get(ctx context.Context, requestID string) (*Fulfillment, error)
	// ByRequestIDs returns the hand-overs of those requests, by request id.
	ByRequestIDs(ctx context.Context, requestIDs []string) (map[string]*Fulfillment, error)
	// Due lists the pending hand-overs due at now, oldest first.
	Due(ctx context.Context, now time.Time, limit int) ([]*Fulfillment, error)
	// Claim moves a pending hand-over to sending and counts the attempt;
	// false when it was no longer pending.
	Claim(ctx context.Context, requestID string, at time.Time) (bool, error)
	// Settle writes how a claimed hand-over ended; only from sending.
	Settle(ctx context.Context, requestID string, out SettleOutcome, at time.Time) error
	// Cancel ends a pending hand-over that must not go out; only from pending.
	Cancel(ctx context.Context, requestID string, state FulfillmentState, reason string, at time.Time) (bool, error)
	// RecoverSending turns the hand-overs a stopped server left sending into
	// uncertain, and returns their request ids.
	RecoverSending(ctx context.Context, reason string, at time.Time) ([]string, error)
	// SetProgress stores a plugin's report when the hand-over (requestID,
	// generation) is the current one, entrusted to pluginID, the request is
	// still approved and handed over (sending, accepted or uncertain), and
	// no final report (imported, failed) came.
	SetProgress(ctx context.Context, requestID string, generation int, pluginID string, p Progress) (ProgressWrite, error)
	// Rearm hands an uncertain, refused, failed or cancelled request over
	// again, or one the plugin reported failed, to pluginID, due now, as the
	// next generation; false when it is in none of those states.
	Rearm(ctx context.Context, requestID, pluginID string, at time.Time) (bool, error)
	// Confirm records that an uncertain hand-over reached the tool
	// (accepted); false when it was not uncertain.
	Confirm(ctx context.Context, requestID string, at time.Time) (bool, error)
	// MarkDone closes the hand-over of a request whose title arrived.
	MarkDone(ctx context.Context, requestID string, at time.Time) error
}

// FulfillerSetting is the administrator's choice of the plugin that takes
// the approved requests; empty when none.
type FulfillerSetting interface {
	FulfillerPluginID(ctx context.Context) (string, error)
	SetFulfillerPluginID(ctx context.Context, pluginID string) error
	// RequesterRefKey is the server's key for the requester references
	// plugins receive; created on first use, then always the same.
	RequesterRefKey(ctx context.Context) ([]byte, error)
}
