package qoe

import (
	"context"
	"errors"
	"testing"
	"time"

	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
)

type stubSessionReader struct {
	filter     domainqoe.ListFilter
	maxSamples int
	detail     *domainqoe.Detail
}

func (s *stubSessionReader) ListSessions(_ context.Context, f domainqoe.ListFilter) ([]domainqoe.Summary, error) {
	s.filter = f
	return nil, nil
}

func (s *stubSessionReader) GetSession(_ context.Context, _ string, maxSamples int) (*domainqoe.Detail, error) {
	s.maxSamples = maxSamples
	return s.detail, nil
}

func TestSessionService_ListWindowIsBounded(t *testing.T) {
	now := time.Date(2030, 1, 10, 12, 0, 0, 0, time.UTC)
	r := &stubSessionReader{}
	svc := NewSessionService(r)
	svc.now = func() time.Time { return now }

	for name, tc := range map[string]struct{ since, want time.Time }{
		"default":  {time.Time{}, now.Add(-DefaultSessionWindow)},
		"future":   {now.Add(time.Hour), now.Add(-DefaultSessionWindow)},
		"too old":  {now.Add(-90 * 24 * time.Hour), now.Add(-MaxSessionWindow)},
		"as asked": {now.Add(-3 * time.Hour), now.Add(-3 * time.Hour)},
	} {
		if _, err := svc.ListSessions(context.Background(), tc.since, 10, "usr-1"); err != nil {
			t.Fatal(err)
		}
		if !r.filter.Since.Equal(tc.want) || r.filter.Limit != 10 || r.filter.UserID != "usr-1" {
			t.Errorf("%s: filter = %+v, want since %v", name, r.filter, tc.want)
		}
	}
}

func TestSessionService_GetBoundsSamplesAndSaysNotFound(t *testing.T) {
	r := &stubSessionReader{}
	svc := NewSessionService(r)
	if _, err := svc.GetSession(context.Background(), "ps-x", 0); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("err = %v, want ErrSessionNotFound", err)
	}
	if r.maxSamples != DefaultSessionSamples {
		t.Fatalf("default samples = %d", r.maxSamples)
	}
	r.detail = &domainqoe.Detail{}
	if _, err := svc.GetSession(context.Background(), "ps-x", 1_000_000); err != nil {
		t.Fatal(err)
	}
	if r.maxSamples != MaxSessionSamples {
		t.Fatalf("capped samples = %d", r.maxSamples)
	}
}
