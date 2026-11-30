package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/webhook"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"github.com/eveyproject/evey/internal/pkg/urlvalidator"
	"github.com/google/uuid"
)

const (
	maxConcurrentDeliveries = 10
	// deliveryTimeout bounds an admin's Test click, who waits on the answer.
	deliveryTimeout = 30 * time.Second
	// attemptTimeout bounds one send, so an event delivery's budget can cover
	// every attempt of the retry schedule (see asyncDeliveryBudget).
	attemptTimeout = 10 * time.Second
)

const (
	signatureHeader = "X-Evey-Signature"
	deliveryHeader  = "X-Evey-Delivery"
	// timestampHeader and signatureV2Header carry the replay-protected proof:
	// the v2 HMAC covers "<timestamp>.<delivery id>.<body>". The legacy
	// signature stays body-only so existing receivers keep verifying.
	timestampHeader   = "X-Evey-Timestamp"
	signatureV2Header = "X-Evey-Signature-V2"
)

var defaultRetryDelays = []time.Duration{1 * time.Second, 5 * time.Second, 30 * time.Second}

// ErrInvalidConfig wraps a rejected webhook configuration (failed Validate or a
// blocked/invalid URL) so the transport can map it to InvalidArgument rather
// than a generic Internal error. Distinguishable with errors.Is.
var ErrInvalidConfig = errors.New("invalid webhook configuration")

// ErrDeliveryFailed wraps a Test() attempt that never got a 2xx response (network
// error, timeout, or non-2xx after every retry) so the transport can map it to a
// client-visible error rather than a generic Internal one - an admin clicking
// "Test" needs to know their webhook target is broken, not see a muted 500.
var ErrDeliveryFailed = errors.New("webhook test delivery failed")

type Service struct {
	repo        webhook.Repository
	deliveries  webhook.DeliveryRepository
	sender      webhook.Sender
	log         *slog.Logger
	validateURL func(string) error
	sem         chan struct{}
	retryDelays []time.Duration
	// box seals the secret and header values on write and opens them only to
	// sign and send. nil keeps them as given (tests).
	box shared.SecretBox
}

func NewService(
	repo webhook.Repository,
	deliveries webhook.DeliveryRepository,
	sender webhook.Sender,
	log *slog.Logger,
	events shared.EventBus,
) *Service {
	s := &Service{
		repo:        repo,
		deliveries:  deliveries,
		sender:      sender,
		log:         log,
		validateURL: urlvalidator.ValidateWebhookURL,
		sem:         make(chan struct{}, maxConcurrentDeliveries),
		retryDelays: defaultRetryDelays,
	}
	events.Subscribe("*", s.handleAny)
	return s
}

func (s *Service) SetURLValidator(fn func(string) error) {
	s.validateURL = fn
}

// SetSecretBox makes the service store the secret and headers encrypted.
func (s *Service) SetSecretBox(box shared.SecretBox) {
	s.box = box
}

// sealSecrets encrypts the secret and every header value of cfg in place.
// Values already sealed (kept from the stored record) stay as they are.
func (s *Service) sealSecrets(cfg *webhook.Config) error {
	if s.box == nil {
		return nil
	}
	sealed, err := s.box.Seal(secretbox.WebhookSecretAAD(cfg.ID), cfg.Secret)
	if err != nil {
		return err
	}
	cfg.Secret = sealed
	if len(cfg.Headers) == 0 {
		return nil
	}
	headers := make(map[string]string, len(cfg.Headers))
	for k, v := range cfg.Headers {
		hv, herr := s.box.Seal(secretbox.WebhookHeaderAAD(cfg.ID, k), v)
		if herr != nil {
			return herr
		}
		headers[k] = hv
	}
	cfg.Headers = headers
	return nil
}

// openSecrets returns the clear secret and headers for one delivery. A value
// that cannot be decrypted behaves as unset: the delivery still goes out,
// unsigned by it or without that header, and the admin page reports it.
func (s *Service) openSecrets(cfg *webhook.Config) (string, map[string]string) {
	if s.box == nil {
		return cfg.Secret, cfg.Headers
	}
	secret, ok := s.box.Open(secretbox.WebhookSecretAAD(cfg.ID), cfg.Secret)
	if !ok {
		s.log.Warn("webhook: signing secret cannot be decrypted, type it again", slog.String("webhook", cfg.ID))
	}
	headers := make(map[string]string, len(cfg.Headers))
	for k, v := range cfg.Headers {
		hv, hok := s.box.Open(secretbox.WebhookHeaderAAD(cfg.ID, k), v)
		if !hok {
			s.log.Warn("webhook: header value cannot be decrypted, type it again", slog.String("webhook", cfg.ID), slog.String("header", k))
			continue
		}
		headers[k] = hv
	}
	return secret, headers
}

// NeedsReentry reports a secret or header value the server cannot decrypt.
func (s *Service) NeedsReentry(cfg *webhook.Config) bool {
	if s.box == nil || cfg == nil {
		return false
	}
	if _, ok := s.box.Open(secretbox.WebhookSecretAAD(cfg.ID), cfg.Secret); !ok {
		return true
	}
	for k, v := range cfg.Headers {
		if _, ok := s.box.Open(secretbox.WebhookHeaderAAD(cfg.ID, k), v); !ok {
			return true
		}
	}
	return false
}

func (s *Service) SetRetryDelays(delays []time.Duration) {
	s.retryDelays = delays
}

func (s *Service) handleAny(ctx context.Context, ev shared.Event) {
	cfgs, err := s.repo.List(ctx)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.log.Error("webhook: list configs failed", slog.Any("err", err))
		}
		return
	}
	for _, cfg := range cfgs {
		if !cfg.Enabled {
			continue
		}
		if !cfg.MatchesEvent(ev.EventName()) {
			continue
		}
		select {
		case s.sem <- struct{}{}:
			go func(c *webhook.Config) {
				defer func() { <-s.sem }()
				defer func() {
					if r := recover(); r != nil {
						s.log.Error("webhook: goroutine panic", slog.Any("recover", r), slog.String("webhook", c.ID))
					}
				}()
				dCtx, cancel := context.WithTimeout(ctx, s.asyncDeliveryBudget())
				defer cancel()
				_, _ = s.deliver(dCtx, c, ev.EventName(), ev)
			}(cfg)
		default:
			s.log.Warn("webhook: delivery queue full, dropping", slog.String("webhook", cfg.ID))
			// Record the drop where the admin reads deliveries: otherwise a
			// saturated pool loses events with no trace outside the server log.
			s.recordDelivery(ctx, &webhook.Delivery{
				ID:        uuid.New().String(),
				WebhookID: cfg.ID,
				Event:     ev.EventName(),
				Error:     "dropped: delivery queue full",
				SentAt:    time.Now(),
			})
		}
	}
}

// deliver sends one event to cfg's URL (signing, retries, timeout) and audits
// the attempt. It returns the outcome (lastErr empty on a 2xx, statusCode the
// receiver's response) so callers like Test - which need to report success or
// failure back to an admin - don't have to duplicate the send/retry logic.
func (s *Service) deliver(ctx context.Context, cfg *webhook.Config, eventName string, payload any) (lastErr string, statusCode int) {
	if err := s.validateURL(cfg.URL); err != nil {
		s.log.Warn("webhook URL blocked", slog.String("webhook", cfg.ID), slog.Any("err", err))
		return err.Error(), 0
	}

	body, err := json.Marshal(map[string]any{
		"event":   eventName,
		"payload": payload,
	})
	if err != nil {
		s.log.Warn("webhook: marshal payload failed", slog.String("webhookID", cfg.ID), slog.Any("err", err))
		return err.Error(), 0
	}

	// The delivery id is minted BEFORE sending and rides every attempt as the
	// X-Evey-Delivery header: delivery is at-least-once (network timeouts make
	// retries indistinguishable from duplicates on the receiving end), so a
	// consumer needs a stable occurrence id to deduplicate on. Previously the
	// id was stored server-side only - never sent - leaving consumers no way
	// to tell a retry from a genuinely new event.
	deliveryID := uuid.New().String()
	lastErr, statusCode = s.attemptDeliver(ctx, cfg, deliveryID, body)

	s.recordDelivery(ctx, &webhook.Delivery{
		ID:         deliveryID,
		WebhookID:  cfg.ID,
		Event:      eventName,
		StatusCode: statusCode,
		Error:      lastErr,
		SentAt:     time.Now(),
	})
	return lastErr, statusCode
}

// recordDelivery persists the audit on a context detached from the delivery
// deadline. A Test call's retries can outlast deliveryTimeout, so when retries
// are exhausted ctx is already expired by the time we get here - and the
// exhausted-retry record is exactly the one worth keeping. Writing under the
// dead ctx would silently drop it; give the write its own short budget.
func (s *Service) recordDelivery(ctx context.Context, d *webhook.Delivery) {
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.deliveries.Create(auditCtx, d); err != nil {
		s.log.Warn("store webhook delivery failed", slog.String("webhookID", d.WebhookID), slog.Any("err", err))
	}
}

// asyncDeliveryBudget is the deadline of an event delivery: every attempt at
// its own timeout plus every backoff, so the last retry is actually sent.
func (s *Service) asyncDeliveryBudget() time.Duration {
	budget := time.Duration(len(s.retryDelays)+1) * attemptTimeout
	for _, d := range s.retryDelays {
		budget += d
	}
	return budget
}

func (s *Service) attemptDeliver(ctx context.Context, cfg *webhook.Config, deliveryID string, body []byte) (string, int) {
	var lastErr string
	var statusCode int

	secret, configured := s.openSecrets(cfg)

	// Configured headers go first and never under the signature or delivery
	// names, in any case: the sender canonicalises keys in map order, so a
	// "x-evey-signature" entry would otherwise replace the HMAC at random.
	headers := make(map[string]string, len(configured)+4)
	for k, v := range configured {
		switch http.CanonicalHeaderKey(k) {
		case signatureHeader, deliveryHeader, timestampHeader, signatureV2Header:
			continue
		}
		headers[k] = v
	}
	headers[signatureHeader] = sign(secret, body)
	headers[deliveryHeader] = deliveryID

	for attempt := 0; attempt <= len(s.retryDelays); attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(s.retryDelays[attempt-1]):
			case <-ctx.Done():
				return ctx.Err().Error(), statusCode
			}
		}

		// Stamped per attempt: a retry after the longest delay must still be fresh.
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		headers[timestampHeader] = ts
		headers[signatureV2Header] = signV2(secret, ts, deliveryID, body)

		attemptCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		sc, err := s.sender.Send(attemptCtx, cfg.URL, headers, body)
		cancel()
		if err != nil {
			lastErr = err.Error()
			s.log.Warn("webhook delivery failed", slog.String("webhook", cfg.ID), slog.Int("attempt", attempt+1), slog.Any("err", err))
			continue
		}
		statusCode = sc

		if sc < 300 {
			return "", statusCode
		}
		lastErr = fmt.Sprintf("HTTP %d", sc)
		s.log.Warn("webhook non-2xx", slog.String("webhook", cfg.ID), slog.Int("status", sc))
	}

	return lastErr, statusCode
}

func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return fmt.Sprintf("sha256=%x", mac.Sum(nil))
}

func signV2(secret, timestamp, deliveryID string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "." + deliveryID + "."))
	mac.Write(body)
	return fmt.Sprintf("sha256=%x", mac.Sum(nil))
}

func (s *Service) Create(ctx context.Context, cfg *webhook.Config) error {
	ctx, span := tracing.StartSpan(ctx, "app.webhook.Create")
	defer span.End()
	cfg.ID = uuid.New().String()
	cfg.CreatedAt = time.Now()
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidConfig, err)
	}
	if err := s.validateURL(cfg.URL); err != nil {
		return fmt.Errorf("%w: invalid URL: %w", ErrInvalidConfig, err)
	}
	if err := s.sealSecrets(cfg); err != nil {
		return err
	}
	return s.repo.Create(ctx, cfg)
}

func (s *Service) List(ctx context.Context) ([]*webhook.Config, error) {
	ctx, span := tracing.StartSpan(ctx, "app.webhook.List")
	defer span.End()
	return s.repo.List(ctx)
}

func (s *Service) Update(ctx context.Context, cfg *webhook.Config) error {
	ctx, span := tracing.StartSpan(ctx, "app.webhook.Update")
	defer span.End()
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidConfig, err)
	}
	if err := s.validateURL(cfg.URL); err != nil {
		return fmt.Errorf("%w: invalid URL: %w", ErrInvalidConfig, err)
	}

	// The client never sees a webhook's secret in clear (grpcapi masks it on
	// every read), so whatever it sends back on Update is either that mask or
	// an empty string - never proof of an intentional change. Both admin UIs
	// round-trip the value they last read, so trusting cfg.Secret verbatim
	// here would overwrite a working secret with "abcd****" and every future
	// delivery would be signed with the mask and silently rejected by the
	// receiver. Resolve against the currently stored secret instead: keep it
	// unless the client actually sent a genuinely new one. If the record can't
	// be read (e.g. a transient repo error), fall through and let repo.Update
	// fail the same way it always did - we only skip the merge, not the write.
	if existing, err := s.repo.GetByID(ctx, cfg.ID); err == nil {
		cfg.Secret = resolveUpdatedSecret(existing.Secret, cfg.Secret)
		cfg.Headers = resolveUpdatedHeaders(existing.Headers, cfg.Headers)
	} else if !errors.Is(err, shared.ErrNotFound) {
		s.log.WarnContext(ctx, "webhook: could not read existing config before update, secret merge skipped", slog.String("webhookID", cfg.ID), slog.Any("err", err))
	}
	if err := s.sealSecrets(cfg); err != nil {
		return err
	}

	return s.repo.Update(ctx, cfg)
}

// resolveUpdatedSecret decides what secret Update should persist, given the
// currently stored one and whatever the client sent. It exists to close a
// data-destruction bug: a client can only ever have seen the masked secret
// (grpcapi.webhookConfigToProto never returns it in clear), so an incoming
// value that reproduces that mask - or is empty, since proto3 can't tell
// "absent" from "" on a bare string field - means "unchanged", not "clear it
// out" or "here is the real secret". Only a value that does NOT match the
// mask of the stored secret is treated as an intentional rotation.
func resolveUpdatedSecret(stored, incoming string) string {
	if incoming == "" {
		return stored
	}
	if constantTimeEqualStrings(incoming, maskStoredSecret(stored)) {
		return stored
	}
	return incoming
}

// resolveUpdatedHeaders is resolveUpdatedSecret for the custom headers, whose
// values are masked on read the same way (they routinely carry a receiver's
// Authorization). Neither admin UI edits headers - the enable toggle sends none
// - so an empty map means "unchanged": persisting it wiped the headers on every
// toggle. A sent value equal to the mask of the stored one keeps the stored
// one; anything else, including a dropped key, is an intentional edit.
func resolveUpdatedHeaders(stored, incoming map[string]string) map[string]string {
	if len(incoming) == 0 {
		return stored
	}
	out := make(map[string]string, len(incoming))
	for k, v := range incoming {
		if prev, ok := stored[k]; ok {
			v = resolveUpdatedSecret(prev, v)
		}
		out[k] = v
	}
	return out
}

// maskStoredSecret is MaskSecret; the merge compares against the very mask
// the transport served.
func maskStoredSecret(s string) string { return MaskSecret(s) }

// MaskSecret is what a client sees of a stored secret or header value: the
// first 4 characters of a clear value, nothing of an encrypted one (its first
// characters are the format prefix, not the secret).
func MaskSecret(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 4 || secretbox.IsSealed(s) {
		return "****"
	}
	return s[:4] + "****"
}

// constantTimeEqualStrings compares two secret-derived values without leaking
// timing information, matching the ConstantTimeCompare pattern already used
// for CSRF and scrape-token checks elsewhere in this codebase.
func constantTimeEqualStrings(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (s *Service) Delete(ctx context.Context, id string) error {
	ctx, span := tracing.StartSpan(ctx, "app.webhook.Delete")
	defer span.End()
	return s.repo.Delete(ctx, id)
}

func (s *Service) ListDeliveries(ctx context.Context, webhookID string, limit int) ([]*webhook.Delivery, error) {
	ctx, span := tracing.StartSpan(ctx, "app.webhook.ListDeliveries")
	defer span.End()
	return s.deliveries.ListByWebhook(ctx, webhookID, limit)
}

// testEventName marks a delivery as an operator-triggered test rather than a
// real domain event, so it is distinguishable in the delivery audit log.
const testEventName = "webhook.test"

// TestResult is the outcome of a manual "Test" ping, returned so the caller
// (the admin HTTP handler) can report both success and failure without
// reaching into delivery internals.
type TestResult struct {
	StatusCode int
	DurationMS int64
}

// Test sends a synthetic event through the exact same delivery path as real
// events (HMAC signature, headers, retries, timeout), so a successful test
// proves the configured URL is actually reachable - not just well-formed. The
// attempt is recorded in the delivery audit log like any other delivery.
func (s *Service) Test(ctx context.Context, id string) (*TestResult, error) {
	ctx, span := tracing.StartSpan(ctx, "app.webhook.Test")
	defer span.End()

	cfg, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	dCtx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	defer cancel()
	start := time.Now()
	lastErr, statusCode := s.deliver(dCtx, cfg, testEventName, map[string]string{"message": "This is a test event from Evey"})
	if lastErr != "" {
		return nil, fmt.Errorf("%w: %s", ErrDeliveryFailed, lastErr)
	}
	return &TestResult{StatusCode: statusCode, DurationMS: time.Since(start).Milliseconds()}, nil
}
