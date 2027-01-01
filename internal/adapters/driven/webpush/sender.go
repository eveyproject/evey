package webpush

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	wp "github.com/SherClockHolmes/webpush-go"
	"github.com/eveyproject/evey/internal/domain/notification"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
)

type Sender struct {
	vapidPublicKey  string
	vapidPrivateKey string
	vapidSubject    string
	httpClient      wp.HTTPClient
}

// fitPayload encodes the message and, when it exceeds max bytes, shortens the
// body (never the title) until it fits, ending it with an ellipsis.
func fitPayload(title, body string, data map[string]string, max int) ([]byte, error) {
	encode := func(b string) ([]byte, error) {
		payload := map[string]any{"title": title, "body": b}
		if len(data) > 0 {
			payload["data"] = data
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal payload: %w", err)
		}
		return raw, nil
	}
	raw, err := encode(body)
	if err != nil || len(raw) <= max {
		return raw, err
	}
	runes := []rune(body)
	lo, hi := 0, len(runes)
	var best []byte
	for lo <= hi {
		mid := (lo + hi) / 2
		cand, err := encode(string(runes[:mid]) + "…")
		if err != nil {
			return nil, err
		}
		if len(cand) <= max {
			best, lo = cand, mid+1
		} else {
			hi = mid - 1
		}
	}
	if best == nil {
		return nil, fmt.Errorf("webpush payload: title alone exceeds %d bytes", max)
	}
	return best, nil
}

func NewSender(publicKey, privateKey, subject string) *Sender {
	return &Sender{
		vapidPublicKey:  publicKey,
		vapidPrivateKey: privateKey,
		vapidSubject:    subject,
		// The push endpoint URL is supplied by the client when it registers a
		// subscription, so delivery must go through the SSRF-safe client: it
		// blocks dialing private/reserved IPs, preventing a malicious client
		// from registering endpoint=http://169.254.169.254/... and turning the
		// server into an internal-network request proxy.
		httpClient: ssrf.SafeHTTPClient(30 * time.Second),
	}
}

// Every message is padded to one record, so its length says nothing about its
// content. A relay to APNs puts the whole encrypted body inside an APNs payload,
// capped at 4 KB and re-encoded on the way (base64 or base85), so a full
// 4096-byte record no longer fits: those subscriptions get a 2048-byte record.
const (
	webRecordSize  = 4096
	apnsRecordSize = 2048
	// aes128gcm header (salt 16, record size 4, key length 1, key 65), the
	// padding delimiter and the authentication tag.
	recordOverhead = 86 + 1 + 16
)

func recordSizeFor(p notification.PushPlatform) int {
	if p == notification.PushPlatformAPNs {
		return apnsRecordSize
	}
	return webRecordSize
}

func (s *Sender) Send(ctx context.Context, sub notification.PushSubscription, title, body string, data map[string]string) error {
	recordSize := recordSizeFor(sub.Platform)
	raw, err := fitPayload(title, body, data, recordSize-recordOverhead)
	if err != nil {
		return err
	}

	wpSub := &wp.Subscription{
		Endpoint: sub.Endpoint,
		Keys: wp.Keys{
			P256dh: sub.P256dh,
			Auth:   sub.Auth,
		},
	}

	opts := &wp.Options{
		VAPIDPublicKey:  s.vapidPublicKey,
		VAPIDPrivateKey: s.vapidPrivateKey,
		Subscriber:      s.vapidSubject,
		RecordSize:      uint32(recordSize),
	}
	if s.httpClient != nil {
		opts.HTTPClient = s.httpClient
	}
	resp, err := wp.SendNotificationWithContext(ctx, raw, wpSub, opts)
	if err != nil {
		return fmt.Errorf("webpush send: %w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}()

	if resp.StatusCode == http.StatusGone {
		return notification.ErrSubscriptionGone
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("webpush send: status %d", resp.StatusCode)
	}
	return nil
}
