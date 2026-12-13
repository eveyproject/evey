package mediarequest

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// sweepDelay gathers the events of one scan (each enriched item publishes
// one) into a single sweep.
const sweepDelay = 5 * time.Second

// maxSweptRequests bounds one sweep: a household's open requests.
const maxSweptRequests = 500

// WithFollowUp enables the arrival tracking: an open request whose title
// reaches the library becomes available.
func (s *Service) WithFollowUp(f mediarequest.FollowUp) *Service {
	s.followUp = f
	return s
}

// SweepAvailable matches every open request against the library by its
// provider id and moves the ones that arrived to available: a movie or a
// series once its item is identified, an album once one edition of its
// MusicBrainz release group is complete. It returns how many moved.
func (s *Service) SweepAvailable(ctx context.Context) (int, error) {
	ctx, span := tracing.StartSpan(ctx, "app.mediarequest.SweepAvailable")
	defer span.End()
	if s.followUp == nil || s.library == nil {
		return 0, nil
	}
	open, err := s.repo.ListAll(ctx, mediarequest.OpenStatuses, maxSweptRequests, 0)
	if err != nil {
		return 0, err
	}
	byType := map[mediarequest.MediaType][]*mediarequest.Request{}
	for _, r := range open {
		if p, _ := r.Identity(); p == "" {
			continue
		}
		byType[r.MediaType] = append(byType[r.MediaType], r)
	}
	moved := 0
	for mt, reqs := range byType {
		keys := make([]string, 0, len(reqs))
		for _, r := range reqs {
			keys = append(keys, ProviderKey(r.Provider, r.ProviderID))
		}
		held, err := s.library.FindByProviderIDs(ctx, string(mt), keys)
		if err != nil {
			return moved, err
		}
		for _, r := range reqs {
			itemID, ok := held[ProviderKey(r.Provider, r.ProviderID)]
			if !ok {
				continue
			}
			provider, providerID := r.Identity()
			now := time.Now()
			changed, err := s.followUp.MarkAvailable(ctx, r.ID, itemID, now)
			if err != nil {
				return moved, err
			}
			if !changed {
				continue
			}
			moved++
			evt := mediarequest.RequestAvailable{
				RequestID: r.ID, ProfileID: r.ProfileID, UserID: r.UserID, MediaType: r.MediaType,
				Provider: provider, ProviderID: providerID,
				Title: r.Title, MediaItemID: itemID, OccurredAt: now,
			}
			if err := s.events.Publish(ctx, evt); err != nil {
				slog.WarnContext(ctx, "publish event", slog.String("event", evt.EventName()), slog.Any("err", err))
			}
		}
	}
	return moved, nil
}

// SubscribeArrivals runs SweepAvailable a few seconds after a scan ends, an
// item's metadata is refreshed (when its provider id becomes known) or a music
// track is added (a folder scan or the library watch publishes no scan end),
// once for a burst of such events.
func (s *Service) SubscribeArrivals(ctx context.Context, bus shared.EventBus) {
	var mu sync.Mutex
	pending := false
	trigger := func(context.Context, shared.Event) {
		mu.Lock()
		defer mu.Unlock()
		if pending {
			return
		}
		pending = true
		time.AfterFunc(sweepDelay, func() {
			mu.Lock()
			pending = false
			mu.Unlock()
			sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			if n, err := s.SweepAvailable(sctx); err != nil {
				slog.WarnContext(sctx, "media request: arrival sweep failed", slog.Any("err", err))
			} else if n > 0 {
				slog.InfoContext(sctx, "media request: requests now available", slog.Int("count", n))
			}
		})
	}
	for _, name := range []string{"library.scan.completed", "metadata.refreshed", "media.item.added", "music.track.added"} {
		bus.Subscribe(name, trigger)
	}
}
