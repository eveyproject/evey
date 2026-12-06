package playback

import (
	"context"
	"sync"
	"time"

	"github.com/eveyproject/evey/internal/domain/playback"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// The served path and the played state of a session are written by their two
// witnesses only (domain/playback/served.go): the HTTP layer reports every
// response that carried media bytes (RecordServed), the player reports what it
// decodes (RecordPlayed). A segment goes out every few seconds per leg; the
// witness keeps the last observation of each live session in memory and
// writes the row when it changes, plus once per witnessRefresh so the "seen
// at" time stays current while nothing changes.

const (
	// witnessRefresh rewrites an unchanged observation, so a session still
	// being fed reads as fed.
	witnessRefresh = 30 * time.Second
	// witnessMissTTL is how long a viewer with no session to attribute to is
	// remembered as such: bytes requested without a session (a prewarm, a
	// player that has not called StartStream yet) do not cost a query each.
	witnessMissTTL = 5 * time.Second
	// castYield is how long the player's own bytes of a leg outrank bytes
	// fetched under a cast token. A sender page keeps a hidden cast element
	// that loads the cast URL to learn its duration: what that element pulled
	// is not what the session plays. Once a receiver really plays, the
	// sender's player stands down, its fetches stop, and the cast bytes are
	// the playback.
	castYield = 20 * time.Second
)

type witnessKey struct{ profileID, mediaID string }

// Viewer is who an observation comes from, as far as its reporter can tell: a
// media response and a player event name a profile and a title, never a
// session. ClientIP is the address the request came from, "" when unknown.
type Viewer struct {
	ProfileID string
	MediaID   string
	ClientIP  string
}

func (v Viewer) key() witnessKey { return witnessKey{v.ProfileID, v.MediaID} }

// witnessRoute is one viewer's way to its session, remembered so a segment
// does not cost a query.
type witnessRoute struct {
	witnessKey
	clientIP string
}

type witnessLookup struct {
	sessionID   string
	missedUntil time.Time // no session to attribute to until then
}

type witnessEntry struct {
	key       witnessKey
	sessionID string
	served    playback.Served
	servedAt  time.Time // last write of served
	// ownVideoAt / ownAudioAt: start of the last response that carried the leg
	// under the player's own token.
	ownVideoAt time.Time
	ownAudioAt time.Time
	played     *playback.Played
	playedAt   time.Time // last write of played
}

// witness serializes the observations of one (profile, media), never those of
// two: every media response waits for its witness before its first byte, so a
// write held up in the database must only hold the playback it writes. mu
// guards the maps and is never held across a query; an entry's fields belong
// to whoever holds its key's lock. Entries are per session: two screens of one
// profile on one title each keep their own.
type witness struct {
	mu      sync.Mutex
	entries map[string]*witnessEntry // by session ID
	routes  map[witnessRoute]witnessLookup
	keys    map[witnessKey]*witnessKeyLock
}

type witnessKeyLock struct {
	mu   sync.Mutex
	refs int
}

// lock takes the lock of one (profile, media) and returns its release.
func (w *witness) lock(k witnessKey) func() {
	w.mu.Lock()
	if w.keys == nil {
		w.keys = make(map[witnessKey]*witnessKeyLock)
	}
	kl := w.keys[k]
	if kl == nil {
		kl = &witnessKeyLock{}
		w.keys[k] = kl
	}
	kl.refs++
	w.mu.Unlock()
	kl.mu.Lock()
	return func() {
		kl.mu.Unlock()
		w.mu.Lock()
		if kl.refs--; kl.refs == 0 {
			delete(w.keys, k)
		}
		w.mu.Unlock()
	}
}

func (w *witness) route(r witnessRoute) (witnessLookup, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	l, ok := w.routes[r]
	return l, ok
}

func (w *witness) setRoute(r witnessRoute, l witnessLookup) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.routes == nil {
		w.routes = make(map[witnessRoute]witnessLookup)
	}
	w.routes[r] = l
}

func (w *witness) entry(sessionID string) *witnessEntry {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.entries[sessionID]
}

// entryOf returns the entry of a live session, seeded from its row on a first
// sight.
func (w *witness) entryOf(sess *playback.PlaySession) *witnessEntry {
	w.mu.Lock()
	defer w.mu.Unlock()
	if e, ok := w.entries[sess.ID]; ok {
		return e
	}
	if w.entries == nil {
		w.entries = make(map[string]*witnessEntry)
	}
	e := &witnessEntry{
		key:       witnessKey{string(sess.ProfileID), string(sess.MediaItemID)},
		sessionID: sess.ID, served: sess.Served, played: sess.Played,
	}
	w.entries[sess.ID] = e
	return e
}

// forget drops what is remembered of a (profile, media): a session started on
// it, and which viewer feeds which session has to be looked at again.
func (w *witness) forget(profileID, mediaID string) {
	k := witnessKey{profileID, mediaID}
	w.mu.Lock()
	defer w.mu.Unlock()
	for r := range w.routes {
		if r.witnessKey == k {
			delete(w.routes, r)
		}
	}
	for id, e := range w.entries {
		if e.key == k {
			delete(w.entries, id)
		}
	}
}

// drop forgets one session that ended, and the ways that led to it.
func (w *witness) drop(sessionID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.entries, sessionID)
	for r, l := range w.routes {
		if l.sessionID == sessionID {
			delete(w.routes, r)
		}
	}
}

// witnessEntry returns the entry of the session a viewer's observation belongs
// to, nil when none can be named. Called with the viewer's key locked: the
// lookup runs under it, which serializes the first sight of a session with
// its concurrent legs (the video and audio segments of one playback).
func (s *CommandService) witnessEntry(ctx context.Context, v Viewer, now time.Time) (*witnessEntry, error) {
	w := &s.witness
	r := witnessRoute{v.key(), v.ClientIP}
	if l, ok := w.route(r); ok {
		if l.sessionID != "" {
			if e := w.entry(l.sessionID); e != nil {
				return e, nil
			}
		} else if now.Before(l.missedUntil) {
			return nil, nil
		}
	}
	sess, err := s.sessionOf(ctx, v)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		w.setRoute(r, witnessLookup{missedUntil: now.Add(witnessMissTTL)})
		return nil, nil
	}
	w.setRoute(r, witnessLookup{sessionID: sess.ID})
	return w.entryOf(sess), nil
}

// sessionOf is the live session a viewer's observation belongs to. One live
// session of the (profile, media): that one. Several, two screens of one
// profile on one title: the one started from the viewer's address when
// exactly one was, otherwise none - an observation that cannot be attributed
// is left out rather than written on another screen's row.
func (s *CommandService) sessionOf(ctx context.Context, v Viewer) (*playback.PlaySession, error) {
	sessions, err := s.sessionQueries.GetActiveByProfile(ctx, v.ProfileID)
	if err != nil {
		return nil, err
	}
	var only, fromAddr *playback.PlaySession
	matches, atAddr := 0, 0
	for _, sess := range sessions {
		if sess == nil || string(sess.MediaItemID) != v.MediaID {
			continue
		}
		matches++
		only = sess
		if v.ClientIP != "" && sess.ClientIP == v.ClientIP {
			atAddr++
			fromAddr = sess
		}
	}
	switch {
	case matches == 1:
		return only, nil
	case atAddr == 1:
		return fromAddr, nil
	}
	return nil, nil
}

// RecordServed is the server's witness: a response carried bytes of one leg
// of the (profile, media) playback, described by l. Only a change of what is
// served (or the refresh) reaches the row.
func (s *CommandService) RecordServed(ctx context.Context, profileID, mediaID string, leg playback.Leg, l playback.ServedLeg) error {
	return s.recordServed(ctx, Viewer{ProfileID: profileID, MediaID: mediaID}, leg, l, false)
}

// RecordServedCast is RecordServed for a response fetched under a cast token.
// It yields to the player's own bytes of the same leg while those are fresh
// (castYield).
func (s *CommandService) RecordServedCast(ctx context.Context, profileID, mediaID string, leg playback.Leg, l playback.ServedLeg) error {
	return s.recordServed(ctx, Viewer{ProfileID: profileID, MediaID: mediaID}, leg, l, true)
}

// RecordServedTo is RecordServed (RecordServedCast when viaCast) for a viewer
// whose address is known, which tells two screens of one profile apart.
func (s *CommandService) RecordServedTo(ctx context.Context, v Viewer, leg playback.Leg, l playback.ServedLeg, viaCast bool) error {
	return s.recordServed(ctx, v, leg, l, viaCast)
}

func (s *CommandService) recordServed(ctx context.Context, v Viewer, leg playback.Leg, l playback.ServedLeg, viaCast bool) error {
	if v.ProfileID == "" || v.MediaID == "" {
		return nil
	}
	now := time.Now()
	if l.At.IsZero() {
		l.At = now
	}
	w := &s.witness
	defer w.lock(v.key())()
	e, err := s.witnessEntry(ctx, v, now)
	if err != nil || e == nil {
		return err
	}
	next := e.served
	cur, own := next.Audio, &e.ownAudioAt
	if leg == playback.LegVideo {
		cur, own = next.Video, &e.ownVideoAt
	}
	switch {
	case viaCast && l.At.Sub(*own) < castYield:
		return nil
	case !viaCast && l.At.After(*own):
		*own = l.At
	}
	// A response that began before the one already recorded is older news,
	// whatever order the two finished in.
	if cur != nil && l.At.Before(cur.At) {
		return nil
	}
	if cur != nil && cur.SameBytes(l) && now.Sub(e.servedAt) < witnessRefresh {
		return nil
	}
	if leg == playback.LegVideo {
		next.Video = &l
	} else {
		next.Audio = &l
	}
	ctx, span := tracing.StartSpan(ctx, "app.playback.RecordServed")
	defer span.End()
	ok, err := s.sessions.SetServed(ctx, e.sessionID, next)
	if err != nil {
		return err
	}
	if !ok {
		// The session ended under us: look again at the next bytes.
		w.drop(e.sessionID)
		return nil
	}
	e.served, e.servedAt = next, now
	return nil
}

// RecordPlayed is the player's witness: what it reports it decodes.
func (s *CommandService) RecordPlayed(ctx context.Context, profileID, mediaID string, p playback.Played) error {
	return s.RecordPlayedBy(ctx, Viewer{ProfileID: profileID, MediaID: mediaID}, p)
}

// RecordPlayedBy is RecordPlayed for a viewer whose address is known.
func (s *CommandService) RecordPlayedBy(ctx context.Context, v Viewer, p playback.Played) error {
	if v.ProfileID == "" || v.MediaID == "" {
		return nil
	}
	now := time.Now()
	defer s.witness.lock(v.key())()
	e, err := s.witnessEntry(ctx, v, now)
	if err != nil || e == nil {
		return err
	}
	return s.writePlayed(ctx, e, p, now)
}

// writePlayed writes a played report on its session's row when it changed (or
// on the refresh). Called with the entry's key locked.
func (s *CommandService) writePlayed(ctx context.Context, e *witnessEntry, p playback.Played, now time.Time) error {
	if p.At.IsZero() {
		p.At = now
	}
	if e.played != nil && e.played.SameState(p) && now.Sub(e.playedAt) < witnessRefresh {
		return nil
	}
	ctx, span := tracing.StartSpan(ctx, "app.playback.RecordPlayed")
	defer span.End()
	ok, err := s.sessions.SetPlayed(ctx, e.sessionID, p)
	if err != nil {
		return err
	}
	if !ok {
		s.witness.drop(e.sessionID)
		return nil
	}
	e.played, e.playedAt = &p, now
	return nil
}

// Heartbeat is a player's progress tick carrying its witness: the tick is
// recorded (ReportProgressBySession), the played report too when the player
// sent one, and the answer is what the session is served - so the player's
// own panel reads the same served path the admin pages do. The tick names its
// session, so the report is written on that session and no other.
func (s *CommandService) Heartbeat(ctx context.Context, sessionID string, positionMs int64, isPaused bool, castDeviceName string, played *playback.Played) (playback.Served, error) {
	session, err := s.reportProgress(ctx, sessionID, positionMs, isPaused, castDeviceName)
	if err != nil {
		return playback.Served{}, err
	}
	w := &s.witness
	defer w.lock(witnessKey{string(session.ProfileID), string(session.MediaItemID)})()
	if played != nil {
		if err := s.writePlayed(ctx, w.entryOf(session), *played, time.Now()); err != nil {
			return playback.Served{}, err
		}
	}
	if e := w.entry(session.ID); e != nil {
		return e.served, nil
	}
	return session.Served, nil
}
