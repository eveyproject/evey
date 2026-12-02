// Package automation is the application service of the administrator's
// automations: their validation, storage, the dispatch of the events that
// trigger them and the history of their sends.
package automation

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/id"
	"github.com/eveyproject/evey/internal/pkg/landest"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// Refusals of a save.
var (
	ErrDemo              = errors.New("automations are locked on a demo instance")
	ErrInvalidName       = errors.New("invalid automation name")
	ErrInvalidTrigger    = errors.New("unknown automation trigger")
	ErrInvalidFilter     = errors.New("invalid automation filter")
	ErrInvalidAction     = errors.New("invalid automation action")
	ErrInvalidMethod     = errors.New("invalid automation method")
	ErrInvalidHeader     = errors.New("invalid automation header")
	ErrInvalidBody       = errors.New("invalid automation body")
	ErrInvalidInject     = errors.New("invalid key injection")
	ErrInvalidTemplate   = plugin.ErrLanInvalidTemplate
	ErrSecretRequired    = errors.New("a key is required for this action")
	ErrSecretInvalid     = errors.New("invalid key")
	ErrUnknownVariable   = automation.ErrUnknownVariable
	ErrNotFound          = automation.ErrNotFound
	ErrTooManyAutomation = errors.New("too many automations")
)

const (
	maxNameRunes    = 80
	maxHeaders      = 20
	maxHeaderValue  = 1024
	maxBodyTemplate = 16 << 10
	maxSecretLen    = 4096
	maxAutomations  = 100
)

// Triggers are the events an automation may start on: every event a webhook
// subscribes to (the contract guard keeps both lists equal), plus "a media
// request was approved".
var Triggers = []string{
	automation.TriggerRequestApproved,
	"backup.created", "backup.failed", "feed.config.changed", "feed.config.removed", "library.created",
	"library.deleted", "library.prune.suspended", "library.scan.completed", "library.scan.started",
	"library.updated", "media.item.added", "media.item.removed", "media.item.updated", "media.marked.watched",
	"media.request.answered", "media.request.available", "media.request.created", "media.trash.finished",
	"metadata.artwork.downloaded", "metadata.override.removed", "metadata.override.set", "metadata.refreshed",
	"music.album.created", "music.track.added", "music.track.deleted", "music.track.removed",
	"music.track.scanned", "notification.created", "photo.added", "photo.removed", "playback.started",
	"playback.stopped", "plugin.error", "plugin.installed", "plugin.started", "plugin.stopped",
	"plugin.uninstalled", "plugin.update.attention", "server.config.changed", "transcode.cancelled",
	"transcode.failed", "transcode.started", "transcoding.derived_cache_full", "trickplay.generated",
	"user.apikey.created", "user.apikey.revoked", "user.created", "user.deleted", "user.disabled",
	"user.enabled", "user.login.failed", "user.login.succeeded", "user.password.changed",
	"user.password.reset_requested", "user.profile.created", "user.profile.deleted",
}

// RequestTrigger reports a trigger whose events carry a media request, so
// the request variables are filled in and the outcome is written on it.
func RequestTrigger(t string) bool {
	return strings.HasPrefix(t, "media.request.")
}

var methods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

// headerNameRe is an HTTP token.
var headerNameRe = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,64}$")

var queryKeyRe = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,64}$`)

// reservedHeaders are names the administrator may not set: the request's
// framing and host, and every header that tells a receiver who the client
// is (the core never forwards a caller's address).
var reservedHeaders = map[string]bool{
	"host": true, "content-length": true, "transfer-encoding": true, "connection": true,
	"te": true, "trailer": true, "upgrade": true, "keep-alive": true, "proxy-connection": true,
	"proxy-authorization": true, "forwarded": true, "via": true, "x-real-ip": true,
	"x-client-ip": true, "true-client-ip": true, "cf-connecting-ip": true, "fastly-client-ip": true,
	"x-cluster-client-ip": true, "client-ip": true,
}

func reservedHeader(name, realIPHeader string) bool {
	l := strings.ToLower(name)
	return reservedHeaders[l] || strings.HasPrefix(l, "x-forwarded-") || strings.HasPrefix(l, "x-evey-") ||
		(realIPHeader != "" && strings.EqualFold(l, realIPHeader))
}

// RequestLookup reads the request an event names.
type RequestLookup interface {
	GetByID(ctx context.Context, id string) (*mediarequest.Request, error)
}

// ExternalIDs fills in what TMDB knows of a title: its IMDb and TVDB ids and,
// for a series, its season numbers.
type ExternalIDs interface {
	ExternalIDs(ctx context.Context, tmdbID string, mediaType mediarequest.MediaType) (imdb, tvdb string, seasons []int, err error)
}

// UserNames resolves the name of a requester.
type UserNames interface {
	UserName(ctx context.Context, userID string) string
}

// Service owns the automations.
type Service struct {
	repo       automation.Repository
	deliveries automation.DeliveryRepository
	requests   RequestLookup
	followUp   mediarequest.FollowUp
	externals  ExternalIDs
	users      UserNames
	box        shared.SecretBox
	log        *slog.Logger

	resolve   Resolver
	reverse   func(ctx context.Context, addr string) ([]string, error)
	probe     Prober
	dockerDNS func() bool
	ownIPs    ssrf.InterfaceAddrsFunc
	now       func() time.Time

	demo         bool
	realIPHeader string
	retryDelays  []time.Duration
	attemptTO    time.Duration
	sem          chan struct{}
	// newLanClient and newPublicClient are overridable in tests: loopback,
	// where an httptest server listens, is refused by both.
	newLanClient    func(ssrf.LanOptions) *http.Client
	newPublicClient func(time.Duration) *http.Client

	// queue is the durable send queue; wake, stop and loopDone drive its
	// sender (Start, Stop).
	queue    automation.Queue
	wake     chan struct{}
	stop     chan struct{}
	stopOnce sync.Once
	loopDone chan struct{}
	// recovered and unresolved belong to the sender: the queue left by the
	// previous run was read, and the sends it had connected not settled yet.
	recovered  bool
	unresolved []*automation.QueuedSend

	wg sync.WaitGroup
}

// Option configures a Service.
type Option func(*Service)

func WithRequests(r RequestLookup, f mediarequest.FollowUp) Option {
	return func(s *Service) { s.requests, s.followUp = r, f }
}

// WithQueue sets the durable send queue.
func WithQueue(q automation.Queue) Option { return func(s *Service) { s.queue = q } }

func WithExternalIDs(e ExternalIDs) Option    { return func(s *Service) { s.externals = e } }
func WithUserNames(u UserNames) Option        { return func(s *Service) { s.users = u } }
func WithSecretBox(b shared.SecretBox) Option { return func(s *Service) { s.box = b } }

// WithReverse replaces the reverse lookup that recognizes a container name.
func WithReverse(f func(ctx context.Context, addr string) ([]string, error)) Option {
	return func(s *Service) { s.reverse = f }
}

func WithResolver(r Resolver) Option     { return func(s *Service) { s.resolve = r } }
func WithProber(p Prober) Option         { return func(s *Service) { s.probe = p } }
func WithDockerDNS(f func() bool) Option { return func(s *Service) { s.dockerDNS = f } }
func WithInterfaceAddrs(f ssrf.InterfaceAddrsFunc) Option {
	return func(s *Service) { s.ownIPs = f }
}
func WithDemo(demo bool) Option                { return func(s *Service) { s.demo = demo } }
func WithRealIPHeader(h string) Option         { return func(s *Service) { s.realIPHeader = h } }
func WithRetryDelays(d []time.Duration) Option { return func(s *Service) { s.retryDelays = d } }
func WithClients(lan func(ssrf.LanOptions) *http.Client, public func(time.Duration) *http.Client) Option {
	return func(s *Service) { s.newLanClient, s.newPublicClient = lan, public }
}

func NewService(repo automation.Repository, deliveries automation.DeliveryRepository, log *slog.Logger, opts ...Option) *Service {
	s := &Service{
		repo:            repo,
		deliveries:      deliveries,
		log:             log,
		resolve:         landest.SystemResolve,
		reverse:         landest.DockerReverse,
		dockerDNS:       landest.ResolvConfIsDockerEmbedded,
		now:             time.Now,
		retryDelays:     []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute},
		attemptTO:       10 * time.Second,
		sem:             make(chan struct{}, 10),
		wake:            make(chan struct{}, 1),
		stop:            make(chan struct{}),
		newLanClient:    ssrf.NewLanHTTPClient,
		newPublicClient: ssrf.SafeHTTPClient,
	}
	for _, o := range opts {
		o(s)
	}
	if s.probe == nil {
		s.probe = s.networkProbe
	}
	if s.queue == nil {
		s.queue = newMemQueue()
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	return s
}

// Subscribe wires the dispatch on every event of the bus.
func (s *Service) Subscribe(bus shared.EventBus) {
	bus.Subscribe("*", s.handleEvent)
}

// SaveInput is one create (ID empty) or change.
type SaveInput struct {
	ID           string
	Name         string
	Enabled      bool
	Trigger      string
	Filter       automation.Filter
	Action       string
	Method       string
	URL          string
	Headers      map[string]string
	BodyTemplate string
	InjectMode   string
	InjectName   string
	// InjectTemplate is the value sent, "{key}" standing for the key.
	InjectTemplate string
	// Secret: empty keeps the stored one when the destination is unchanged.
	Secret              string
	ConfirmedIP         string
	ConfirmedCertSHA256 string
	ActorID             string
}

// Actions of a save, for the audit.
const (
	ActionCreate = "create"
	ActionChange = "change"
	ActionDelete = "delete"
)

// SaveResult is what Save did.
type SaveResult struct {
	Action   string
	Previous *automation.Automation
	Current  *automation.Automation
	// PlainHTTPToLAN: the key and the data cross the local network unencrypted.
	PlainHTTPToLAN bool
}

func normalizeName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || utf8.RuneCountInString(n) > maxNameRunes || !utf8.ValidString(n) {
		return "", ErrInvalidName
	}
	for _, r := range n {
		if unicode.IsControl(r) {
			return "", ErrInvalidName
		}
	}
	return n, nil
}

func checkFilter(f automation.Filter) (automation.Filter, error) {
	f.MediaType = strings.ToLower(strings.TrimSpace(f.MediaType))
	f.LibraryID = strings.TrimSpace(f.LibraryID)
	f.UserID = strings.TrimSpace(f.UserID)
	switch f.MediaType {
	case "", "movie", "tv", "music":
	default:
		return f, ErrInvalidFilter
	}
	for _, v := range []string{f.LibraryID, f.UserID} {
		if len(v) > 64 || strings.IndexFunc(v, unicode.IsSpace) >= 0 {
			return f, ErrInvalidFilter
		}
	}
	return f, nil
}

func (s *Service) checkHeaders(h map[string]string, action string) (map[string]string, error) {
	if len(h) > maxHeaders {
		return nil, ErrInvalidHeader
	}
	out := make(map[string]string, len(h))
	for k, v := range h {
		k = strings.TrimSpace(k)
		if !headerNameRe.MatchString(k) || reservedHeader(k, s.realIPHeader) {
			return nil, ErrInvalidHeader
		}
		if action == automation.ActionWebhook && strings.EqualFold(k, "Content-Type") {
			return nil, ErrInvalidHeader
		}
		if len(v) > maxHeaderValue {
			return nil, ErrInvalidHeader
		}
		for i := range len(v) {
			if v[i] < 0x20 || v[i] > 0x7e {
				return nil, ErrInvalidHeader
			}
		}
		for prev := range out {
			if strings.EqualFold(prev, k) {
				return nil, ErrInvalidHeader
			}
		}
		out[k] = v
	}
	return out, nil
}

func (s *Service) checkInject(mode, name, tmpl string, headers map[string]string) (string, string, string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	name = strings.TrimSpace(name)
	switch mode {
	case "", automation.InjectNone:
		return automation.InjectNone, "", plugin.LanInjectKeyPlaceholder, nil
	case automation.InjectHeader:
		if !headerNameRe.MatchString(name) || reservedHeader(name, s.realIPHeader) {
			return "", "", "", ErrInvalidInject
		}
		for k := range headers {
			if strings.EqualFold(k, name) {
				return "", "", "", ErrInvalidInject
			}
		}
	case automation.InjectQuery:
		if !queryKeyRe.MatchString(name) {
			return "", "", "", ErrInvalidInject
		}
	default:
		return "", "", "", ErrInvalidInject
	}
	t, err := plugin.NormalizeLanInjectTemplate(tmpl)
	if err != nil {
		return "", "", "", err
	}
	return mode, name, t, nil
}

func (s *Service) openSecret(a *automation.Automation) (string, bool) {
	if s.box == nil {
		return a.Secret, true
	}
	return s.box.Open(secretbox.AutomationSecretAAD(a.ID), a.Secret)
}

// SecretNeedsReentry reports a stored key the server cannot decrypt.
func (s *Service) SecretNeedsReentry(a *automation.Automation) bool {
	if a == nil || a.Secret == "" {
		return false
	}
	_, ok := s.openSecret(a)
	return !ok
}

func sameEndpoint(a, b *automation.Automation) bool {
	return a.Scheme == b.Scheme && a.Host == b.Host && a.Port == b.Port && a.Network == b.Network &&
		a.PinnedIP == b.PinnedIP && a.DynamicDNS == b.DynamicDNS
}

// Save creates (ID empty) or changes an automation. A LAN destination is
// stored only at the address the administrator confirmed (and, over HTTPS,
// with the certificate key they confirmed).
func (s *Service) Save(ctx context.Context, in SaveInput) (*SaveResult, error) {
	ctx, span := tracing.StartSpan(ctx, "app.automation.Save")
	defer span.End()
	if s.demo {
		return nil, ErrDemo
	}
	var prev *automation.Automation
	if in.ID != "" {
		p, err := s.repo.Get(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		prev = p
	} else {
		all, err := s.repo.List(ctx)
		if err != nil {
			return nil, err
		}
		if len(all) >= maxAutomations {
			return nil, ErrTooManyAutomation
		}
	}
	next, t, err := s.draft(in)
	if err != nil {
		return nil, err
	}
	next.CreatedBy, next.CreatedAt, next.UpdatedAt = in.ActorID, s.now().UTC(), s.now().UTC()
	if prev != nil {
		next.CreatedBy, next.CreatedAt = prev.CreatedBy, prev.CreatedAt
	} else {
		next.ID = id.New("aut-")
	}

	place, err := s.place(ctx, t.Host)
	if err != nil {
		return nil, err
	}
	next.Network, next.DynamicDNS = place.Network, place.Dynamic
	if place.Network == automation.NetworkLAN {
		if !place.Dynamic {
			confirmed := net.ParseIP(strings.TrimSpace(in.ConfirmedIP))
			if confirmed == nil || !confirmed.Equal(place.IP) {
				return nil, ErrIPChanged
			}
			next.PinnedIP = place.IP.String()
		}
		if t.Scheme == "https" {
			cert, perr := s.probe(ctx, t, place.IP, place.Network)
			if perr != nil || cert == nil {
				return nil, ErrUnreachable
			}
			got := ssrf.SPKISHA256(cert)
			if !strings.EqualFold(got, strings.TrimSpace(in.ConfirmedCertSHA256)) {
				return nil, ErrCertChanged
			}
			next.CertSHA256 = got
		}
	}

	needsSecret := next.Action == automation.ActionWebhook || next.InjectMode != automation.InjectNone
	if needsSecret {
		secret, kept := in.Secret, false
		if secret == "" && prev != nil && sameEndpoint(prev, next) && prev.Secret != "" {
			if _, ok := s.openSecret(prev); ok {
				secret, kept = prev.Secret, true
			}
		}
		if secret == "" {
			return nil, ErrSecretRequired
		}
		if !kept {
			if len(secret) > maxSecretLen || strings.IndexFunc(secret, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 || secretbox.IsSealed(secret) {
				return nil, ErrSecretInvalid
			}
			if s.box != nil {
				sealed, serr := s.box.Seal(secretbox.AutomationSecretAAD(next.ID), secret)
				if serr != nil {
					return nil, serr
				}
				secret = sealed
			}
		}
		next.Secret = secret
	}

	if err := s.repo.Upsert(ctx, next); err != nil {
		return nil, err
	}
	res := &SaveResult{Action: ActionCreate, Previous: prev, Current: next,
		PlainHTTPToLAN: next.Network == automation.NetworkLAN && next.Scheme == "http"}
	if prev != nil {
		res.Action = ActionChange
	}
	return res, nil
}

// draft checks what the administrator typed, everything but where the address
// leads, and returns the automation it describes, not stored and without a key.
func (s *Service) draft(in SaveInput) (*automation.Automation, Target, error) {
	name, err := normalizeName(in.Name)
	if err != nil {
		return nil, Target{}, err
	}
	if !slices.Contains(Triggers, in.Trigger) {
		return nil, Target{}, ErrInvalidTrigger
	}
	filter, err := checkFilter(in.Filter)
	if err != nil {
		return nil, Target{}, err
	}
	t, err := ParseTarget(in.URL)
	if err != nil {
		return nil, Target{}, err
	}
	next := &automation.Automation{
		ID: in.ID, Name: name, Enabled: in.Enabled, Trigger: in.Trigger, Filter: filter,
		Scheme: t.Scheme, Host: t.Host, Port: t.Port, PathTemplate: t.Path,
	}

	switch in.Action {
	case automation.ActionWebhook:
		next.Action = automation.ActionWebhook
		next.Method = http.MethodPost
		next.InjectMode, next.InjectTemplate = automation.InjectNone, plugin.LanInjectKeyPlaceholder
	case automation.ActionHTTP:
		next.Action = automation.ActionHTTP
		m := strings.ToUpper(strings.TrimSpace(in.Method))
		if !slices.Contains(methods, m) {
			return nil, Target{}, ErrInvalidMethod
		}
		next.Method = m
		if len(in.BodyTemplate) > maxBodyTemplate || !utf8.ValidString(in.BodyTemplate) {
			return nil, Target{}, ErrInvalidBody
		}
		if terr := automation.CheckTemplate(in.BodyTemplate); terr != nil {
			return nil, Target{}, terr
		}
		next.BodyTemplate = in.BodyTemplate
	default:
		return nil, Target{}, ErrInvalidAction
	}
	if next.Headers, err = s.checkHeaders(in.Headers, next.Action); err != nil {
		return nil, Target{}, err
	}
	if next.Action == automation.ActionHTTP {
		if next.InjectMode, next.InjectName, next.InjectTemplate, err = s.checkInject(in.InjectMode, in.InjectName, in.InjectTemplate, next.Headers); err != nil {
			return nil, Target{}, err
		}
	}
	return next, t, nil
}

// SetEnabled switches an automation on or off.
func (s *Service) SetEnabled(ctx context.Context, id string, enabled bool) (*automation.Automation, error) {
	if s.demo {
		return nil, ErrDemo
	}
	if err := s.repo.SetEnabled(ctx, id, enabled); err != nil {
		return nil, err
	}
	return s.repo.Get(ctx, id)
}

// Delete removes an automation and its history; it returns what was removed.
func (s *Service) Delete(ctx context.Context, id string) (*automation.Automation, error) {
	if s.demo {
		return nil, ErrDemo
	}
	prev, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.Delete(ctx, id); err != nil {
		return nil, err
	}
	return prev, nil
}

func (s *Service) List(ctx context.Context) ([]*automation.Automation, error) {
	return s.repo.List(ctx)
}

// CountForApprovedRequest counts the enabled automations on "request
// approved" whose filter lets through a request of this media type made by
// this user: the ones an approval would be sent to.
func (s *Service) CountForApprovedRequest(ctx context.Context, mediaType mediarequest.MediaType, userID string) (int, error) {
	ctx, span := tracing.StartSpan(ctx, "app.automation.CountForApprovedRequest")
	defer span.End()
	all, err := s.repo.List(ctx)
	if err != nil {
		return 0, err
	}
	f := &eventFacts{mediaType: string(mediaType), userID: userID}
	n := 0
	for _, a := range all {
		if a.Enabled && a.Trigger == automation.TriggerRequestApproved && filterMatches(a.Filter, f) {
			n++
		}
	}
	return n, nil
}

func (s *Service) Get(ctx context.Context, id string) (*automation.Automation, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) ListDeliveries(ctx context.Context, automationID string, limit int) ([]*automation.Delivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.deliveries.ListByAutomation(ctx, automationID, limit)
}

// AuditDetails is what an audit entry records of an automation: never the
// key, never a header value.
func AuditDetails(a *automation.Automation) map[string]any {
	if a == nil {
		return map[string]any{}
	}
	headers := slices.Sorted(maps.Keys(a.Headers))
	return map[string]any{
		"id": a.ID, "name": a.Name, "enabled": a.Enabled, "trigger": a.Trigger,
		"filter_media_type": a.Filter.MediaType, "filter_library_id": a.Filter.LibraryID, "filter_user_id": a.Filter.UserID,
		"action": a.Action, "method": a.Method, "scheme": a.Scheme, "host": a.Host, "port": a.Port,
		"path": a.PathTemplate, "network": a.Network, "ip": a.PinnedIP, "dynamic_dns": a.DynamicDNS,
		"cert_sha256": a.CertSHA256, "header_names": headers,
		"inject_mode": a.InjectMode, "inject_name": a.InjectName, "inject_template": a.InjectTemplate,
		"has_secret": a.Secret != "",
	}
}
