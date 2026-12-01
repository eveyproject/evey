package mediarequest

import (
	"time"

	"github.com/eveyproject/evey/internal/domain/shared"
)

// RequestCreated is published when a user submits a new media request. The
// notification service subscribes to it to page the operators (admin-only).
type RequestCreated struct {
	RequestID  string
	ProfileID  shared.ProfileID // requester
	UserID     string
	MediaType  MediaType
	Title      string
	OccurredAt time.Time
}

// EventName implements shared.Event.
func (RequestCreated) EventName() string { return "media.request.created" }

// RequestAnswered is published when an operator answers a request. The
// notification service subscribes to it to notify the requester.
type RequestAnswered struct {
	RequestID  string
	ProfileID  shared.ProfileID // requester (the notification target)
	Title      string
	Status     Status
	Note       string
	OccurredAt time.Time
	// Quiet: the operator made and approved the request in one act, so
	// nobody waits for the answer. Automations and webhooks still receive
	// the event; the requester's notification is not sent.
	Quiet bool `json:",omitempty"`
}

// EventName implements shared.Event.
func (RequestAnswered) EventName() string { return "media.request.answered" }

// RequestAvailable: the requested title arrived in the library, matched by
// its provider id at a scan.
type RequestAvailable struct {
	RequestID   string
	ProfileID   shared.ProfileID
	UserID      string
	MediaType   MediaType
	Title       string
	MediaItemID string
	OccurredAt  time.Time
}

func (RequestAvailable) EventName() string { return "media.request.available" }

var (
	_ shared.Event = RequestAvailable{}
	_ shared.Event = RequestCreated{}
	_ shared.Event = RequestAnswered{}
)
