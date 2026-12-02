// Package automation holds the administrator's automations: when an Evey
// event happens, the server sends a request to one of the administrator's
// tools, on the internet or on the local network.
package automation

import (
	"context"
	"errors"
	"time"
)

// Action kinds.
const (
	// ActionWebhook sends the Evey webhook payload, signed (HMAC, v1 and v2).
	ActionWebhook = "webhook"
	// ActionHTTP sends a request the administrator wrote: method, path,
	// headers and a body with variables the event fills in.
	ActionHTTP = "http"
)

// Networks a destination lives on.
const (
	// NetworkPublic: an address on the internet, reached through the SSRF
	// guarded client, re-resolved at each connection.
	NetworkPublic = "public"
	// NetworkLAN: an address of the administrator's network, confirmed when
	// the automation is saved and the only one ever dialed.
	NetworkLAN = "lan"
)

// How the key travels to the destination of a request action.
const (
	InjectNone   = "none"
	InjectHeader = "header"
	InjectQuery  = "query"
)

// TriggerRequestApproved is the trigger "a media request was approved": a
// media.request.answered event whose status is approved. It is no bus event
// of its own, so the existing webhooks see nothing new.
const TriggerRequestApproved = "media.request.approved"

// TestEvent names the synthetic event of a Test click.
const TestEvent = "automation.test"

// Filter narrows the events an automation acts on; an empty field matches
// every event. A set field never matches an event that does not carry it.
type Filter struct {
	MediaType string
	LibraryID string
	UserID    string
}

// Automation is one trigger, one optional filter and one action.
type Automation struct {
	ID      string
	Name    string
	Enabled bool
	Trigger string
	Filter  Filter

	Action string
	Method string
	Scheme string
	Host   string
	Port   int
	// PathTemplate is the path and query, variables allowed; never a host.
	PathTemplate string

	Network    string
	PinnedIP   string
	DynamicDNS bool
	CertSHA256 string

	Headers      map[string]string
	BodyTemplate string

	InjectMode     string
	InjectName     string
	InjectTemplate string
	// Secret is the HMAC secret of a webhook action or the injected key of a
	// request action, encrypted at rest.
	Secret string

	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Outcomes of a send, as the history shows them.
const (
	// OutcomeDelivered: the tool answered 2xx.
	OutcomeDelivered = "delivered"
	// OutcomeFailed: the send ended without a 2xx, and either nothing left
	// the server or the tool answered.
	OutcomeFailed = "failed"
	// OutcomeUncertain: the request may have reached the tool but no answer
	// came back (connection cut, timeout, server stopped). It is never sent
	// again automatically unless its method is idempotent.
	OutcomeUncertain = "uncertain"
)

// Delivery is one send of an automation, as the history shows it: never the
// response body. ID is the delivery id sent to the tool (X-Evey-Delivery),
// the same at every attempt and at a manual resend.
type Delivery struct {
	ID           string
	AutomationID string
	Event        string
	RequestID    string
	Test         bool
	StatusCode   int
	Error        string
	Outcome      string
	// Attempts is the number of attempts made.
	Attempts int
	SentAt   time.Time
	// Resendable: the send is kept in the queue for a manual resend.
	Resendable bool
}

// States of a queued send.
const (
	// QueuePending waits for its next attempt; nothing of a past attempt
	// reached the tool, or the method is idempotent.
	QueuePending = "pending"
	// QueueSending is claimed by the sender, no connection established yet.
	QueueSending = "sending"
	// QueueSent: a connection to the tool was established for the current
	// attempt, so the request may have reached it. Written before any byte
	// of the request.
	QueueSent = "sent"
	// QueueHeld ended without a delivery; kept for a manual resend until the
	// retention drops it.
	QueueHeld = "held"
)

// QueuedSend is one send waiting in, or held by, the durable queue: what is
// needed to send it again after a restart, rendered once at the event.
type QueuedSend struct {
	ID           string
	AutomationID string
	Event        string
	RequestID    string
	// Payload is the event as JSON, the body of a webhook action.
	Payload       string
	Vars          Vars
	State         string
	Attempts      int
	NextAttemptAt time.Time
	CreatedAt     time.Time
}

// Queue is the durable send queue.
type Queue interface {
	// Enqueue adds a pending send; false when the queue holds max sends.
	Enqueue(ctx context.Context, q *QueuedSend, maxRows int) (bool, error)
	// Claim moves up to limit due pending sends to QueueSending.
	Claim(ctx context.Context, now time.Time, limit int) ([]*QueuedSend, error)
	// SetState moves a send to state; attempts and next are written with it.
	SetState(ctx context.Context, id, state string, attempts int, next time.Time) error
	// Next is when the earliest pending send is due; false when none is.
	Next(ctx context.Context) (time.Time, bool, error)
	// MarkSent moves a claimed send to QueueSent.
	MarkSent(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
	// Requeue moves a held send of the automation back to pending, due now,
	// with its attempts reset; false when there is none.
	Requeue(ctx context.Context, automationID, id string, now time.Time) (bool, error)
	// Recover runs at start, before any claim: claimed sends that never
	// connected go back to pending, and the ones that did are returned.
	Recover(ctx context.Context) ([]*QueuedSend, error)
	// Prune drops the held sends last changed before heldBefore and returns
	// the pending ones created and last changed before pendingBefore, and the
	// sent ones last changed before pendingBefore, removed too.
	Prune(ctx context.Context, heldBefore, pendingBefore time.Time) ([]*QueuedSend, error)
}

// ErrNotFound: no automation with that id.
var ErrNotFound = errors.New("automation not found")

// Repository stores the automations.
type Repository interface {
	List(ctx context.Context) ([]*Automation, error)
	// Get returns ErrNotFound for an unknown id.
	Get(ctx context.Context, id string) (*Automation, error)
	Upsert(ctx context.Context, a *Automation) error
	SetEnabled(ctx context.Context, id string, enabled bool) error
	// Delete reports whether a row was removed.
	Delete(ctx context.Context, id string) (bool, error)
}

// DeliveryRepository stores the send history.
type DeliveryRepository interface {
	// Create stores one outcome; a later outcome of the same send (a manual
	// resend) replaces it.
	Create(ctx context.Context, d *Delivery) error
	ListByAutomation(ctx context.Context, automationID string, limit int) ([]*Delivery, error)
}
