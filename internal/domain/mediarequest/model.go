// Package mediarequest is the domain for user-submitted media requests: a
// user asks the operator to add a movie/series/album, the operator moderates
// (approve / reject / later) with a note, and the requester is notified.
package mediarequest

import (
	"errors"
	"strings"
	"time"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/mbid"
)

// MediaType is the kind of media a request targets.
type MediaType string

const (
	MediaTypeMovie MediaType = "movie"
	MediaTypeTV    MediaType = "tv"
	MediaTypeMusic MediaType = "music"
)

// IsValid reports whether the media type is one Evey understands.
func (m MediaType) IsValid() bool {
	switch m {
	case MediaTypeMovie, MediaTypeTV, MediaTypeMusic:
		return true
	}
	return false
}

// Status is the moderation state of a request.
type Status string

const (
	// StatusPending is the initial state: awaiting an operator decision.
	StatusPending Status = "pending"
	// StatusApproved means the operator accepted the request.
	StatusApproved Status = "approved"
	// StatusRejected means the operator declined it.
	StatusRejected Status = "rejected"
	// StatusLater means the operator deferred it (a soft "not now").
	StatusLater Status = "later"
	// StatusAvailable: the title arrived in the library (matched by provider
	// id at a scan), whatever the request's answer was.
	StatusAvailable Status = "available"
)

// IsValid reports whether the status is a known moderation state.
func (s Status) IsValid() bool {
	switch s {
	case StatusPending, StatusApproved, StatusRejected, StatusLater, StatusAvailable:
		return true
	}
	return false
}

// OpenStatuses are the states a request waits in: an arrival in the library
// makes any of them available.
var OpenStatuses = []Status{StatusPending, StatusApproved, StatusLater}

// IsAnswer reports whether the status is an operator decision (i.e. not the
// initial pending state). Answering a request transitions it to one of these.
func (s Status) IsAnswer() bool {
	switch s {
	case StatusApproved, StatusRejected, StatusLater:
		return true
	}
	return false
}

// Domain errors.
var (
	ErrNotFound  = errors.New("media request not found")
	ErrNotOwner  = errors.New("media request not owned by caller")
	ErrDisabled  = errors.New("media requests are disabled for this user")
	ErrDuplicate = errors.New("an open request already exists for this title")
	// ErrAlreadyHeld guards the pointless request: the server already holds this
	// exact title. Enforced here, not just greyed out in the UI - the client is
	// not the authority on what the library contains.
	ErrAlreadyHeld = errors.New("this title is already in the library")
	// ErrProviderMismatch refuses a request whose id cannot name its media
	// type: an album under a film's tmdb id hands a plugin the wrong title.
	ErrProviderMismatch = errors.New("the provider id does not fit the media type")
	// ErrNotReopenable: only a request whose title arrived can be asked again.
	ErrNotReopenable = errors.New("only an available request can be reopened")
)

// Request is a single user-submitted media request.
type Request struct {
	ID        string
	ProfileID shared.ProfileID // requester's profile (who asked, and who gets the answer notification)
	UserID    string           // requester's account (drives per-user access checks)
	MediaType MediaType

	// Provider identifies the metadata source the requester picked the title
	// from (tmdb / imdb / musicbrainz). ProviderID is that source's id. Both
	// may be empty for a free-text request that resolved to no external match.
	Provider   string
	ProviderID string

	Title     string
	Year      *int
	PosterURL string
	// Overview, ReleaseDate and Rating are what the requester saw when picking
	// the title, kept so the operator can judge the request without opening a
	// browser. Rating is on a 0-10 scale; all three are optional.
	Overview    string
	ReleaseDate *time.Time
	Rating      *float64

	Status    Status
	AdminNote string // operator's handwritten note, surfaced to the requester
	// AnsweredBy is the profile of the operator who answered; empty while pending.
	AnsweredBy shared.ProfileID

	CreatedAt  time.Time
	UpdatedAt  time.Time
	AnsweredAt *time.Time

	// The automation the request was last sent to and its answer: an HTTP
	// status, or why nothing came back.
	AutomationID         string
	AutomationName       string
	AutomationStatusCode int
	AutomationError      string
	AutomationSentAt     *time.Time
	// AvailableAt and MediaItemID: when and as what the title arrived.
	AvailableAt *time.Time
	MediaItemID string
}

// Outcome is what an automation's send did for a request.
type Outcome struct {
	AutomationID   string
	AutomationName string
	StatusCode     int
	Error          string
	SentAt         time.Time
}

// Validate enforces the aggregate invariants.
func (r *Request) Validate() error {
	if r.ID == "" {
		return errors.New("media request requires an ID")
	}
	if r.ProfileID == "" {
		return errors.New("media request requires a profile ID")
	}
	if r.UserID == "" {
		return errors.New("media request requires a user ID")
	}
	if !r.MediaType.IsValid() {
		return errors.New("media request requires a valid media type")
	}
	if r.Title == "" {
		return errors.New("media request requires a title")
	}
	if !r.Status.IsValid() {
		return errors.New("media request has an invalid status")
	}
	return nil
}

// Option customises a Request at construction.
type Option func(*Request)

// WithYear sets the release year.
func WithYear(year int) Option {
	return func(r *Request) { r.Year = &year }
}

// WithPosterURL sets the poster URL the requester saw when picking the title.
func WithPosterURL(url string) Option {
	return func(r *Request) { r.PosterURL = url }
}

// WithOverview sets the synopsis the requester saw.
func WithOverview(overview string) Option {
	return func(r *Request) { r.Overview = overview }
}

// WithReleaseDate sets the provider's premiere date.
func WithReleaseDate(d time.Time) Option {
	return func(r *Request) { r.ReleaseDate = &d }
}

// WithRating sets the community rating (0-10).
func WithRating(rating float64) Option {
	return func(r *Request) { r.Rating = &rating }
}

// WithProvider records the metadata source and its id for the picked title.
func WithProvider(provider, providerID string) Option {
	return func(r *Request) {
		r.Provider = provider
		r.ProviderID = providerID
	}
}

// NewRequest is the canonical constructor. Required identity fields (id,
// profile, user, media type, title) are positional so construction never
// succeeds with them missing; everything else is an option. Stamps timestamps,
// defaults the status to pending, and validates.
func NewRequest(id string, profileID shared.ProfileID, userID string, mediaType MediaType, title string, opts ...Option) (*Request, error) {
	now := time.Now()
	r := &Request{
		ID:        id,
		ProfileID: profileID,
		UserID:    userID,
		MediaType: mediaType,
		Title:     title,
		Status:    StatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	for _, opt := range opts {
		opt(r)
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return r, nil
}

// Answer transitions a pending request to an operator decision, attaching the
// note and the answering operator's profile. Returns an error if the status is
// not an answer state.
func (r *Request) Answer(status Status, note string, answeredBy shared.ProfileID) error {
	if !status.IsAnswer() {
		return errors.New("answer requires approved, rejected or later")
	}
	now := time.Now()
	r.Status = status
	r.AdminNote = note
	r.AnsweredBy = answeredBy
	r.AnsweredAt = &now
	r.UpdatedAt = now
	return r.Validate()
}

// Reopen puts an available request back to approved: its title arrived, then
// left the library, and the operator asks for it again. The same request
// carries the new ask, since a profile holds one request per title that is
// not rejected. The arrival and the earlier answer's note are cleared: they
// describe the ask that ended.
func (r *Request) Reopen(answeredBy shared.ProfileID) error {
	if r.Status != StatusAvailable {
		return ErrNotReopenable
	}
	now := time.Now()
	r.Status = StatusApproved
	r.AdminNote = ""
	r.AnsweredBy = answeredBy
	r.AnsweredAt = &now
	r.UpdatedAt = now
	r.AvailableAt = nil
	r.MediaItemID = ""
	return r.Validate()
}

// IsMusicBrainzID reports whether s is a MusicBrainz id: a lowercase UUID,
// 8-4-4-4-12 hexadecimal digits. A request's id comes from the requester's
// client, so only this shape is passed on.
func IsMusicBrainzID(s string) bool { return mbid.Valid(s) }

// ProviderMusicBrainz is the only source a music request's id comes from.
const ProviderMusicBrainz = "musicbrainz"

// ProviderFits reports whether a request of media type mt may carry the id
// providerID of provider. The one rule creation and every consumer (plugin,
// automation, webhook, library lookup) share:
//   - music names an album's MusicBrainz id, nothing else;
//   - a film or a series never names a MusicBrainz id; a tmdb id is digits,
//     an imdb id tt and digits; another catalogue of films and series keeps
//     its own ids;
//   - a free request names neither, and half a reference (a provider without
//     its id, an id without its provider) is kept as sent: it names no title,
//     so no consumer is handed it (Identity), but a named provider must still
//     be one of the media type's.
func ProviderFits(mt MediaType, provider, providerID string) bool {
	if !mt.IsValid() {
		return false
	}
	if provider == "" {
		return true
	}
	if mt == MediaTypeMusic {
		return provider == ProviderMusicBrainz && (providerID == "" || IsMusicBrainzID(providerID))
	}
	switch provider {
	case ProviderMusicBrainz:
		return false
	case "tmdb":
		return providerID == "" || allDigits(providerID)
	case "imdb":
		return providerID == "" || strings.HasPrefix(providerID, "tt") && allDigits(providerID[2:])
	}
	return true
}

// Identity is the request's provider and id when both are there and fit its
// media type, and nothing otherwise: a request stored before the rule held at
// creation never hands a consumer an id that names another kind of title.
func (r *Request) Identity() (provider, providerID string) {
	if r.Provider == "" || r.ProviderID == "" || !ProviderFits(r.MediaType, r.Provider, r.ProviderID) {
		return "", ""
	}
	return r.Provider, r.ProviderID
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
