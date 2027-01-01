package notification

import (
	"context"
	"errors"
	"log/slog"

	"github.com/eveyproject/evey/internal/domain/notification"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// push.go holds notification persistence + web-push dispatch and the push
// subscription management API. persistAndDispatch is the shared "persist +
// push + publish" primitive used by both the batching path and the event
// handlers.

// fanoutID is one id per fan-out (shared by its per-profile rows); locale is
// the profile's, for the push title.
func (s *CommandService) persistAndDispatch(ctx context.Context, n *notification.Notification, push pushSpec, locale, fanoutID string) {
	if createErr := s.repo.Create(ctx, n); createErr != nil {
		slog.WarnContext(ctx, "create notification failed", slog.String("profileID", string(n.ProfileID)), slog.Any("err", createErr))
		return
	}
	s.sendPush(ctx, n.ProfileID, push.resolveTitle(s.translator, locale), push.resolveBody(s.translator, locale, n.Message), pushData(n))
	evt := notification.NotificationCreated{
		NotificationID: n.ID,
		ProfileID:      n.ProfileID,
		Type:           n.Type,
		Title:          n.Title,
		MediaItemID:    n.MediaItemID,
		OccurredAt:     n.CreatedAt,
		FanoutID:       fanoutID,
		TitleKey:       push.key,
		TitleParams:    push.params,
		TitleFallback:  push.fallback,
		Message:        n.Message,
		BodyKey:        push.bodyKey,
		BodyParams:     push.bodyParams,
	}
	if pubErr := s.events.Publish(ctx, evt); pubErr != nil {
		slog.WarnContext(ctx, "publish notification.created", slog.Any("err", pubErr))
	}
}

// pushData carries where a click on the push leads, the same places as the
// in-app list (notificationUrl in the web app). Nil when there is none: the
// service worker then opens the home page.
func pushData(n *notification.Notification) map[string]string {
	var url string
	switch n.Type {
	case notification.TypeMediaRequest:
		url = "/admin/media-requests"
	case notification.TypePluginUpdateHeld, notification.TypePluginUpdateRefused:
		url = "/admin/plugins"
	case notification.TypeRequestAnswered:
		url = "/requests"
	default:
		if n.MediaItemID == "" {
			return nil
		}
		url = "/media/" + string(n.MediaItemID)
	}
	return map[string]string{"url": url}
}

func (s *CommandService) sendPush(ctx context.Context, profileID shared.ProfileID, title, message string, data map[string]string) {
	if s.push == nil || s.subs == nil {
		return
	}
	subs, err := s.subs.GetByProfile(ctx, profileID)
	if err != nil {
		slog.WarnContext(ctx, "webpush: get subscriptions failed", slog.String("profileID", string(profileID)), slog.Any("err", err))
		return
	}
	for _, sub := range subs {
		sendErr := s.push.Send(ctx, sub, title, message, data)
		if sendErr == nil {
			continue
		}
		if errors.Is(sendErr, notification.ErrSubscriptionGone) {
			// The endpoint is permanently dead (410); prune it so we stop
			// retrying it on every future notification.
			if delErr := s.subs.DeleteByEndpoint(ctx, sub.UserID, sub.Endpoint); delErr != nil {
				slog.WarnContext(ctx, "webpush: delete gone subscription failed", slog.String("endpoint", sub.Endpoint), slog.Any("err", delErr))
			}
			continue
		}
		slog.WarnContext(ctx, "webpush: send failed", slog.String("profileID", string(profileID)), slog.String("endpoint", sub.Endpoint), slog.Any("err", sendErr))
	}
}

func (s *CommandService) UpsertPushSubscription(ctx context.Context, userID shared.UserID, profileID shared.ProfileID, endpoint, p256dh, auth string, platform notification.PushPlatform) error {
	ctx, span := tracing.StartSpan(ctx, "app.notification.UpsertPushSubscription")
	defer span.End()
	if s.subs == nil {
		return nil
	}
	return s.subs.Upsert(ctx, userID, profileID, endpoint, p256dh, auth, platform)
}

func (s *CommandService) DeletePushByEndpoint(ctx context.Context, userID shared.UserID, endpoint string) error {
	ctx, span := tracing.StartSpan(ctx, "app.notification.DeletePushByEndpoint")
	defer span.End()
	if s.subs == nil {
		return nil
	}
	return s.subs.DeleteByEndpoint(ctx, userID, endpoint)
}

func (s *CommandService) DeletePushByUser(ctx context.Context, userID shared.UserID) error {
	ctx, span := tracing.StartSpan(ctx, "app.notification.DeletePushByUser")
	defer span.End()
	if s.subs == nil {
		return nil
	}
	return s.subs.DeleteByUser(ctx, userID)
}
