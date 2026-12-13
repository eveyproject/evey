package mediarequest

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/metadata"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/id"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// The requests an administrator makes for titles the libraries miss: asked
// from an admin page by their TMDB id, resolved here (never from what the
// page says of them) and created already approved, so the automations on
// "request approved" forward them.

// MaxMissingItems bounds one preview or one creation.
const MaxMissingItems = 50

// missingProvider is the only catalog the missing titles are named in.
const missingProvider = "tmdb"

var (
	// ErrMissingUnsupportedType: only films can be asked this way. A request
	// has no seasons, so a series cannot say what is missing of it.
	ErrMissingUnsupportedType = errors.New("only movies are supported yet: series are not")
	// ErrMissingInvalidItems: no item, too many, or an id that is no TMDB id.
	ErrMissingInvalidItems = errors.New("1 to 50 movies with a positive TMDB id are required")
)

// MissingItem names one title by its TMDB id.
type MissingItem struct {
	MediaType mediarequest.MediaType
	TmdbID    int
}

// MissingState is what asking for an item would do.
type MissingState string

const (
	// MissingOK: a request would be created.
	MissingOK MissingState = "ok"
	// MissingAlreadyRequested: an open request exists, whoever asked.
	MissingAlreadyRequested MissingState = "already_requested"
	// MissingInLibrary: the libraries hold the title.
	MissingInLibrary MissingState = "in_library"
	// MissingUnknown: neither Evey's catalog nor its source knows the id.
	MissingUnknown MissingState = "unknown"
	// MissingLookupFailed: the catalog does not know the id and the source
	// could not be asked in time. Asking again may name it.
	MissingLookupFailed MissingState = "lookup_failed"
)

// The source is asked for the titles the stored catalog does not hold, this
// many at a time and for this long in all: one preview must not hold the
// admin page for the source's own timeouts and retries, item after item.
const missingLookupConcurrency = 4

var missingLookupBudget = 10 * time.Second

// MissingPreview is one item as the server resolved it.
type MissingPreview struct {
	MissingItem
	Title     string
	Year      int
	PosterURL string
	State     MissingState

	part *library.CollectionPart
}

// MissingRequested is one request created.
type MissingRequested struct {
	MissingItem
	RequestID string
}

// MissingSkipped is one item left out, and why (a MissingState but ok).
type MissingSkipped struct {
	MissingItem
	Reason MissingState
}

// MissingFailed is one item whose request could not be stored.
type MissingFailed struct {
	MissingItem
	Message string
}

// MissingOutcome is what one creation did, item by item.
type MissingOutcome struct {
	Requested []MissingRequested
	Skipped   []MissingSkipped
	Failed    []MissingFailed
}

// PartLookup reads what Evey stored of saga films, by TMDB id.
type PartLookup interface {
	PartsByTmdbIDs(ctx context.Context, tmdbIDs []int) (map[int]library.CollectionPart, error)
}

// ApprovedAutomations counts the enabled automations an approved request of
// this media type, made by this user, would be sent to.
type ApprovedAutomations interface {
	CountForApprovedRequest(ctx context.Context, mediaType mediarequest.MediaType, userID string) (int, error)
}

// WithPartLookup resolves a missing film from the stored catalog first.
func (s *Service) WithPartLookup(p PartLookup) *Service {
	s.parts = p
	return s
}

// WithApprovedAutomations enables the count a preview reports.
func (s *Service) WithApprovedAutomations(a ApprovedAutomations) *Service {
	s.automations = a
	return s
}

// checkMissingItems validates the items and drops the repeats, in order.
func checkMissingItems(items []MissingItem) ([]MissingItem, error) {
	if len(items) == 0 || len(items) > MaxMissingItems {
		return nil, ErrMissingInvalidItems
	}
	seen := make(map[MissingItem]bool, len(items))
	out := make([]MissingItem, 0, len(items))
	for _, it := range items {
		if it.MediaType == mediarequest.MediaTypeTV {
			return nil, ErrMissingUnsupportedType
		}
		if it.MediaType != mediarequest.MediaTypeMovie || it.TmdbID <= 0 {
			return nil, ErrMissingInvalidItems
		}
		if !seen[it] {
			seen[it] = true
			out = append(out, it)
		}
	}
	return out, nil
}

// resolveMissing works out each item's state. A title that could be asked
// takes its name from the stored catalog, and from the source only when the
// catalog does not hold it: a held or already asked title is refused without
// being named.
func (s *Service) resolveMissing(ctx context.Context, items []MissingItem) ([]MissingPreview, error) {
	ids := make([]int, len(items))
	providerIDs := make([]string, len(items))
	keys := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.TmdbID
		providerIDs[i] = strconv.Itoa(it.TmdbID)
		keys[i] = ProviderKey(missingProvider, providerIDs[i])
	}
	held := map[string]string{}
	if s.library != nil {
		h, err := s.library.FindByProviderIDs(ctx, string(mediarequest.MediaTypeMovie), keys)
		if err != nil {
			return nil, err
		}
		held = h
	}
	// An available request is not open: its title arrived, and when the
	// libraries no longer hold it, asking again reopens it (createApproved).
	open, err := s.repo.OpenByProviderIDs(ctx, mediarequest.MediaTypeMovie, missingProvider, providerIDs)
	if err != nil {
		return nil, err
	}
	parts := map[int]library.CollectionPart{}
	if s.parts != nil {
		if parts, err = s.parts.PartsByTmdbIDs(ctx, ids); err != nil {
			return nil, err
		}
	}

	out := make([]MissingPreview, len(items))
	var unnamed []int
	for i, it := range items {
		p := MissingPreview{MissingItem: it, State: MissingOK}
		if part, ok := parts[it.TmdbID]; ok && part.Title != "" {
			p.part = &part
			p.Title, p.PosterURL = part.Title, sanitizePosterURL(part.PosterURL)
			if part.ReleaseDate != nil {
				p.Year = part.ReleaseDate.Year()
			}
		}
		switch {
		case held[keys[i]] != "":
			p.State = MissingInLibrary
		case open[providerIDs[i]] != "":
			p.State = MissingAlreadyRequested
		case p.part == nil:
			unnamed = append(unnamed, i)
		}
		out[i] = p
	}
	s.lookupMissing(ctx, out, unnamed)
	return out, nil
}

// sourceLookup is what the source answered for the preview at idx.
type sourceLookup struct {
	idx   int
	cand  Candidate
	state MissingState
}

// lookupMissing asks the catalog source for the previews at idx, a few at a
// time and within missingLookupBudget in all. The lookups hand their answers
// over a channel and never touch previews: one that outlives the budget
// finishes alone, and its item reads lookup_failed.
func (s *Service) lookupMissing(ctx context.Context, previews []MissingPreview, idx []int) {
	if len(idx) == 0 {
		return
	}
	var source metadata.MetadataProvider
	for _, p := range s.providers {
		if p.Name() == missingProvider {
			source = p
			break
		}
	}
	if source == nil {
		for _, i := range idx {
			previews[i].State = MissingUnknown
		}
		return
	}
	ctx, cancel := context.WithTimeout(ctx, missingLookupBudget)
	defer cancel()
	answers := make(chan sourceLookup, len(idx))
	slots := make(chan struct{}, missingLookupConcurrency)
	for _, i := range idx {
		previews[i].State = MissingLookupFailed
		go func(i int, tmdbID string) {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			cand, state := sourceCandidate(ctx, source, tmdbID)
			answers <- sourceLookup{idx: i, cand: cand, state: state}
		}(i, strconv.Itoa(previews[i].TmdbID))
	}
	for range idx {
		select {
		case a := <-answers:
			p := &previews[a.idx]
			p.State = a.state
			if a.state != MissingOK {
				continue
			}
			p.Title, p.PosterURL = a.cand.Title, sanitizePosterURL(a.cand.PosterURL)
			if a.cand.Year != nil {
				p.Year = *a.cand.Year
			}
			p.part = &library.CollectionPart{TmdbID: p.TmdbID, Title: p.Title, ReleaseDate: a.cand.ReleaseDate, PosterURL: p.PosterURL}
		case <-ctx.Done():
			slog.WarnContext(ctx, "media request: missing title lookups cut short", slog.Int("asked", len(idx)), slog.Any("err", ctx.Err()))
			return
		}
	}
}

// sourceCandidate asks the catalog source (through its cache) for one film.
// A source that says the id does not exist reads unknown; one that could not
// answer reads lookup_failed, so a source that is down is not taken for a
// list of ids that exist nowhere.
func sourceCandidate(ctx context.Context, source metadata.MetadataProvider, tmdbID string) (Candidate, MissingState) {
	res, err := source.GetByProviderID(ctx, tmdbID, string(mediarequest.MediaTypeMovie))
	switch {
	case errors.Is(err, shared.ErrNotFound):
		return Candidate{}, MissingUnknown
	case err != nil:
		slog.WarnContext(ctx, "media request: missing title lookup failed", slog.String("tmdb_id", tmdbID), slog.Any("err", err))
		return Candidate{}, MissingLookupFailed
	case res == nil || res.Title == "":
		return Candidate{}, MissingUnknown
	}
	return toCandidate(missingProvider, *res), MissingOK
}

// OpenFilmRequests maps the TMDB ids of films that have an open request,
// whoever asked, to its status.
func (s *Service) OpenFilmRequests(ctx context.Context, tmdbIDs []int) (map[int]mediarequest.Status, error) {
	ctx, span := tracing.StartSpan(ctx, "app.mediarequest.OpenFilmRequests")
	defer span.End()
	out := map[int]mediarequest.Status{}
	if len(tmdbIDs) == 0 {
		return out, nil
	}
	ids := make([]string, len(tmdbIDs))
	for i, n := range tmdbIDs {
		ids[i] = strconv.Itoa(n)
	}
	open, err := s.repo.OpenByProviderIDs(ctx, mediarequest.MediaTypeMovie, missingProvider, ids)
	if err != nil {
		return nil, err
	}
	for _, n := range tmdbIDs {
		if st, ok := open[strconv.Itoa(n)]; ok {
			out[n] = st
		}
	}
	return out, nil
}

// PreviewMissing says, for each item, what the server knows of it and what
// asking for it would do, and how many enabled automations would receive an
// approved request made by this user.
func (s *Service) PreviewMissing(ctx context.Context, userID string, items []MissingItem) ([]MissingPreview, int, error) {
	ctx, span := tracing.StartSpan(ctx, "app.mediarequest.PreviewMissing")
	defer span.End()
	items, err := checkMissingItems(items)
	if err != nil {
		return nil, 0, err
	}
	previews, err := s.resolveMissing(ctx, items)
	if err != nil {
		return nil, 0, err
	}
	matching := 0
	if s.automations != nil {
		if matching, err = s.automations.CountForApprovedRequest(ctx, mediarequest.MediaTypeMovie, userID); err != nil {
			return nil, 0, err
		}
	}
	return previews, matching, nil
}

// CreateApproved creates one approved request per item that can be asked, in
// the administrator's name. The per-user request access rule does not apply:
// it gates what users ask the operator, and here the operator decides. An
// item already requested by anyone, held, unknown or not looked up is
// skipped; one whose request cannot be stored fails alone. The profile's own
// request for a title that arrived and left the library again is reopened.
//
// Each request created or reopened publishes one RequestAnswered, marked Quiet: the
// automations and webhooks receive the approval, the administrator is not
// notified of an answer to a request made in the same act. RequestCreated is
// not published: it announces a request waiting for an operator, and this
// one never waits.
func (s *Service) CreateApproved(ctx context.Context, profileID shared.ProfileID, userID string, items []MissingItem) (MissingOutcome, error) {
	ctx, span := tracing.StartSpan(ctx, "app.mediarequest.CreateApproved")
	defer span.End()
	items, err := checkMissingItems(items)
	if err != nil {
		return MissingOutcome{}, err
	}
	previews, err := s.resolveMissing(ctx, items)
	if err != nil {
		return MissingOutcome{}, err
	}
	// From the first write on, nothing depends on the caller staying: a
	// request stored and not announced is forwarded by no automation, and
	// reads already requested ever after.
	ctx = context.WithoutCancel(ctx)
	var out MissingOutcome
	for _, p := range previews {
		if p.State != MissingOK {
			out.Skipped = append(out.Skipped, MissingSkipped{MissingItem: p.MissingItem, Reason: p.State})
			continue
		}
		req, err := s.createApproved(ctx, profileID, userID, p)
		switch {
		case errors.Is(err, mediarequest.ErrDuplicate):
			// Lost a race with another request for the title: same answer
			// as if it had been there when the items were resolved.
			out.Skipped = append(out.Skipped, MissingSkipped{MissingItem: p.MissingItem, Reason: MissingAlreadyRequested})
		case err != nil:
			slog.WarnContext(ctx, "media request: approved request not stored", slog.Int("tmdb_id", p.TmdbID), slog.Any("err", err))
			out.Failed = append(out.Failed, MissingFailed{MissingItem: p.MissingItem, Message: "the request could not be stored"})
		default:
			out.Requested = append(out.Requested, MissingRequested{MissingItem: p.MissingItem, RequestID: req.ID})
		}
	}
	return out, nil
}

func (s *Service) createApproved(ctx context.Context, profileID shared.ProfileID, userID string, p MissingPreview) (*mediarequest.Request, error) {
	opts := []mediarequest.Option{mediarequest.WithProvider(missingProvider, strconv.Itoa(p.TmdbID))}
	if p.Year > 0 {
		opts = append(opts, mediarequest.WithYear(p.Year))
	}
	if p.PosterURL != "" {
		opts = append(opts, mediarequest.WithPosterURL(p.PosterURL))
	}
	if p.part.ReleaseDate != nil && !p.part.ReleaseDate.IsZero() {
		opts = append(opts, mediarequest.WithReleaseDate(*p.part.ReleaseDate))
	}
	req, err := mediarequest.NewRequest(id.New("req-"), profileID, userID, p.MediaType, p.Title, opts...)
	if err != nil {
		return nil, err
	}
	if err = req.Answer(mediarequest.StatusApproved, "", profileID); err != nil {
		return nil, err
	}
	// One write of the approved request: a request stored pending and
	// approved by a second write would sit in the moderation queue if the
	// second failed. What comes back is the request stored, which is the
	// profile's earlier one when that was reopened.
	req, err = s.repo.CreateOrReopenApproved(ctx, req)
	if err != nil {
		return nil, err
	}
	provider, providerID := req.Identity()
	evt := mediarequest.RequestAnswered{
		RequestID:  req.ID,
		ProfileID:  req.ProfileID,
		MediaType:  req.MediaType,
		Provider:   provider,
		ProviderID: providerID,
		Title:      req.Title,
		Status:     req.Status,
		OccurredAt: *req.AnsweredAt,
		Quiet:      true,
	}
	if err := s.events.Publish(ctx, evt); err != nil {
		slog.WarnContext(ctx, "publish event", slog.String("event", evt.EventName()), slog.Any("err", err))
	}
	return req, nil
}
