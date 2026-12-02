package qoe

import (
	"context"
	"errors"
	"time"

	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

const (
	// DefaultSessionWindow is how far back the recent-sessions list looks
	// when the caller names no start.
	DefaultSessionWindow = 24 * time.Hour
	// MaxSessionWindow bounds it: the CMCD table is purged after its
	// retention anyway.
	MaxSessionWindow = 31 * 24 * time.Hour
	// DefaultSessionSamples / MaxSessionSamples bound the CMCD records one
	// session detail carries (the most recent ones).
	DefaultSessionSamples = 500
	MaxSessionSamples     = 5000
)

// ErrSessionNotFound: no play session has that id.
var ErrSessionNotFound = errors.New("qoe: session not found")

// SessionService reads play sessions back with their quality.
type SessionService struct {
	reader domainqoe.SessionReader
	now    func() time.Time
}

func NewSessionService(reader domainqoe.SessionReader) *SessionService {
	return &SessionService{reader: reader, now: time.Now}
}

// ListSessions returns the sessions started since `since` (zero: the last
// DefaultSessionWindow), newest first, at most limit of them.
func (s *SessionService) ListSessions(ctx context.Context, since time.Time, limit int, userID string) ([]domainqoe.Summary, error) {
	ctx, span := tracing.StartSpan(ctx, "app.qoe.ListSessions")
	defer span.End()
	now := s.now()
	if since.IsZero() || since.After(now) {
		since = now.Add(-DefaultSessionWindow)
	}
	if oldest := now.Add(-MaxSessionWindow); since.Before(oldest) {
		since = oldest
	}
	return s.reader.ListSessions(ctx, domainqoe.ListFilter{Since: since, Limit: limit, UserID: userID})
}

// GetSession returns one session with its timeline; maxSamples <= 0 takes
// the default.
func (s *SessionService) GetSession(ctx context.Context, sessionID string, maxSamples int) (*domainqoe.Detail, error) {
	ctx, span := tracing.StartSpan(ctx, "app.qoe.GetSession")
	defer span.End()
	switch {
	case maxSamples <= 0:
		maxSamples = DefaultSessionSamples
	case maxSamples > MaxSessionSamples:
		maxSamples = MaxSessionSamples
	}
	d, err := s.reader.GetSession(ctx, sessionID, maxSamples)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, ErrSessionNotFound
	}
	return d, nil
}
