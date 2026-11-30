package grpcapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appactivity "github.com/eveyproject/evey/internal/app/activity"
	appautomation "github.com/eveyproject/evey/internal/app/automation"
	activityfakes "github.com/eveyproject/evey/internal/domain/activity/fakes"
	"github.com/eveyproject/evey/internal/domain/automation"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
)

const automationTestSecret = "radarr-api-key-1234"

type memAutomations struct {
	mu   sync.Mutex
	rows map[string]automation.Automation
	sent map[string]automation.Delivery
}

func (m *memAutomations) List(context.Context) ([]*automation.Automation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*automation.Automation{}
	for _, a := range m.rows {
		out = append(out, &a)
	}
	slices.SortFunc(out, func(a, b *automation.Automation) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (m *memAutomations) Get(_ context.Context, id string) (*automation.Automation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.rows[id]
	if !ok {
		return nil, automation.ErrNotFound
	}
	return &a, nil
}

func (m *memAutomations) Upsert(_ context.Context, a *automation.Automation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[a.ID] = *a
	return nil
}

func (m *memAutomations) SetEnabled(_ context.Context, id string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.rows[id]
	if !ok {
		return automation.ErrNotFound
	}
	a.Enabled = enabled
	m.rows[id] = a
	return nil
}

func (m *memAutomations) Delete(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.rows[id]
	delete(m.rows, id)
	return ok, nil
}

func (m *memAutomations) Create(_ context.Context, d *automation.Delivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent[d.ID] = *d
	return nil
}

func (m *memAutomations) ListByAutomation(_ context.Context, id string, limit int) ([]*automation.Delivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*automation.Delivery{}
	for _, d := range m.sent {
		if d.AutomationID == id {
			out = append(out, &d)
		}
	}
	slices.SortFunc(out, func(a, b *automation.Delivery) int { return b.SentAt.Compare(a.SentAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

type automationHandlerFixture struct {
	h     *automationHandler
	svc   *appautomation.Service
	rows  *memAutomations
	audit *activityfakes.FakeAuditLogRepository
	hits  atomic.Int32
	// cut closes the connection after reading the request, before answering.
	cut atomic.Bool
}

func newAutomationHandlerFixture(t *testing.T, demo bool) *automationHandlerFixture {
	t.Helper()
	f := &automationHandlerFixture{
		rows:  &memAutomations{rows: map[string]automation.Automation{}, sent: map[string]automation.Delivery{}},
		audit: activityfakes.NewFakeAuditLogRepository(),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.hits.Add(1)
		if f.cut.Load() {
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = conn.Close()
			}
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}}}
	f.svc = appautomation.NewService(f.rows, f.rows, nil,
		appautomation.WithResolver(func(_ context.Context, host string) ([]net.IP, error) {
			switch host {
			case "radarr.lan":
				return []net.IP{net.ParseIP("192.168.50.10")}, nil
			case "hooks.example":
				return []net.IP{net.ParseIP("93.184.216.34")}, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host}
		}),
		appautomation.WithDockerDNS(func() bool { return false }),
		appautomation.WithInterfaceAddrs(func() ([]net.Addr, error) {
			return []net.Addr{&net.IPNet{IP: net.ParseIP("172.30.0.5"), Mask: net.CIDRMask(16, 32)}}, nil
		}),
		appautomation.WithProber(nil),
		appautomation.WithRetryDelays([]time.Duration{time.Millisecond}),
		appautomation.WithClients(func(ssrf.LanOptions) *http.Client { return client }, func(time.Duration) *http.Client { return client }),
		appautomation.WithDemo(demo),
	)
	act := appactivity.NewCommandService(activityfakes.NewFakeLoginHistoryRepository(), activityfakes.NewFakeServerMetricRepository(), f.audit, sharedfakes.NewFakeEventBus())
	f.h = &automationHandler{svc: f.svc, activitySvc: act, translator: eveyi18n.NewEmpty()}
	return f
}

func (f *automationHandlerFixture) save(t *testing.T, req *eveyv1.SaveAutomationRequest) *eveyv1.Automation {
	t.Helper()
	a, err := f.h.SaveAutomation(ctxWithClaims("adm-1", "prf-adm", true), req)
	require.NoError(t, err)
	return a
}

func radarrRequest() *eveyv1.SaveAutomationRequest {
	return &eveyv1.SaveAutomationRequest{
		Name: "Movies", Enabled: true, Trigger: "library.scan.completed", Action: automation.ActionHTTP, Method: "POST",
		Url: "http://radarr.lan:7878/api/v3/movie", BodyTemplate: `{"title":"{{title}}"}`,
		InjectMode: "header", InjectName: "X-Api-Key", InjectValueTemplate: "{key}", Secret: automationTestSecret,
		ConfirmedIp: "192.168.50.10",
	}
}

func TestAutomationHandler_SaveListAndDeleteNeverShowTheKey(t *testing.T) {
	f := newAutomationHandlerFixture(t, false)
	a := f.save(t, radarrRequest())
	assert.True(t, a.GetHasSecret())
	assert.Equal(t, "http://radarr.lan:7878/api/v3/movie", a.GetUrl())
	assert.Equal(t, automation.NetworkLAN, a.GetNetwork())
	assert.Equal(t, "192.168.50.10", a.GetPinnedIp())
	assert.True(t, a.GetPlainHttpLan())

	list, err := f.h.ListAutomations(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.ListAutomationsRequest{})
	require.NoError(t, err)
	require.Len(t, list.GetAutomations(), 1)
	raw, err := json.Marshal(list)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), automationTestSecret)

	_, err = f.h.DeleteAutomation(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.DeleteAutomationRequest{Id: a.GetId()})
	require.NoError(t, err)

	for _, action := range []string{"automation_create", "automation_delete"} {
		entries := auditEntries(t, f.audit, action)
		require.Len(t, entries, 1, action)
		b, err := json.Marshal(entries[0])
		require.NoError(t, err)
		assert.NotContains(t, string(b), automationTestSecret, action)
		assert.Contains(t, string(b), "radarr.lan", action)
	}
}

func TestAutomationHandler_RefusalsAreTranslatedCodes(t *testing.T) {
	f := newAutomationHandlerFixture(t, false)
	ctx := ctxWithClaims("adm-1", "prf-adm", true)
	cases := map[string]struct {
		mutate func(r *eveyv1.SaveAutomationRequest)
		code   codes.Code
	}{
		"loopback":         {func(r *eveyv1.SaveAutomationRequest) { r.Url = "http://127.0.0.1:7878/" }, codes.InvalidArgument},
		"credentials":      {func(r *eveyv1.SaveAutomationRequest) { r.Url = "http://u:p@radarr.lan/" }, codes.InvalidArgument},
		"unresolved":       {func(r *eveyv1.SaveAutomationRequest) { r.Url = "http://nowhere.lan/" }, codes.FailedPrecondition},
		"unconfirmed":      {func(r *eveyv1.SaveAutomationRequest) { r.ConfirmedIp = "192.168.50.11" }, codes.FailedPrecondition},
		"forwarded header": {func(r *eveyv1.SaveAutomationRequest) { r.Headers = map[string]string{"X-Forwarded-For": "1.2.3.4"} }, codes.InvalidArgument},
		"unknown variable": {func(r *eveyv1.SaveAutomationRequest) { r.BodyTemplate = `{"x":"{{nope}}"}` }, codes.InvalidArgument},
		"no key":           {func(r *eveyv1.SaveAutomationRequest) { r.Secret = "" }, codes.InvalidArgument},
		"trigger":          {func(r *eveyv1.SaveAutomationRequest) { r.Trigger = "server.exploded" }, codes.InvalidArgument},
	}
	for name, c := range cases {
		req := radarrRequest()
		c.mutate(req)
		_, err := f.h.SaveAutomation(ctx, req)
		require.Error(t, err, name)
		assert.Equal(t, c.code, status.Code(err), name)
		assert.NotContains(t, err.Error(), automationTestSecret, name)
	}
	_, err := f.h.SetAutomationEnabled(ctx, &eveyv1.SetAutomationEnabledRequest{Id: "aut-none", Enabled: true})
	assert.Equal(t, codes.NotFound, status.Code(err))
	assert.Empty(t, auditEntries(t, f.audit, "automation_create"))
}

func TestAutomationHandler_DemoLocksTheWrites(t *testing.T) {
	f := newAutomationHandlerFixture(t, true)
	ctx := ctxWithClaims("adm-1", "prf-adm", true)
	_, err := f.h.SaveAutomation(ctx, radarrRequest())
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = f.h.ProbeAutomationTarget(ctx, &eveyv1.ProbeAutomationTargetRequest{Url: "http://radarr.lan:7878/"})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = f.h.ResendAutomationDelivery(ctx, &eveyv1.ResendAutomationDeliveryRequest{AutomationId: "a", DeliveryId: "d"})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = f.h.ListAutomations(ctx, &eveyv1.ListAutomationsRequest{})
	assert.NoError(t, err)
}

// A POST cut after the tool read it shows as uncertain and resendable; the
// resend goes through the handler, once, and is audited.
func TestAutomationHandler_UncertainSendIsResentOnlyOnRequest(t *testing.T) {
	f := newAutomationHandlerFixture(t, false)
	ctx := ctxWithClaims("adm-1", "prf-adm", true)
	a := f.save(t, radarrRequest())
	f.cut.Store(true)
	bus := sharedfakes.NewFakeEventBus()
	f.svc.Subscribe(bus)
	require.NoError(t, bus.Publish(context.Background(), scanDone{LibraryID: "lib-1"}))
	f.svc.Wait()
	require.EqualValues(t, 1, f.hits.Load())

	list, err := f.h.ListAutomationDeliveries(ctx, &eveyv1.ListAutomationDeliveriesRequest{AutomationId: a.GetId(), Limit: 10})
	require.NoError(t, err)
	require.Len(t, list.GetDeliveries(), 1)
	d := list.GetDeliveries()[0]
	assert.Equal(t, automation.OutcomeUncertain, d.GetOutcome())
	// Resendable comes from the stored queue (the Postgres tests cover it).
	assert.EqualValues(t, 1, d.GetAttempts())
	got, err := f.h.ListAutomations(ctx, &eveyv1.ListAutomationsRequest{})
	require.NoError(t, err)
	assert.Equal(t, automation.OutcomeUncertain, got.GetAutomations()[0].GetLastOutcome())

	_, err = f.h.ResendAutomationDelivery(ctx, &eveyv1.ResendAutomationDeliveryRequest{AutomationId: a.GetId(), DeliveryId: "nope"})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	_, err = f.h.ResendAutomationDelivery(ctx, &eveyv1.ResendAutomationDeliveryRequest{AutomationId: "aut-none", DeliveryId: d.GetId()})
	assert.Equal(t, codes.NotFound, status.Code(err))

	f.cut.Store(false)
	_, err = f.h.ResendAutomationDelivery(ctx, &eveyv1.ResendAutomationDeliveryRequest{AutomationId: a.GetId(), DeliveryId: d.GetId()})
	require.NoError(t, err)
	f.svc.Wait()
	require.EqualValues(t, 2, f.hits.Load())
	list, err = f.h.ListAutomationDeliveries(ctx, &eveyv1.ListAutomationDeliveriesRequest{AutomationId: a.GetId(), Limit: 10})
	require.NoError(t, err)
	require.Len(t, list.GetDeliveries(), 1, "the resend's outcome replaces the uncertain one")
	assert.Equal(t, automation.OutcomeDelivered, list.GetDeliveries()[0].GetOutcome())
	assert.EqualValues(t, 201, list.GetDeliveries()[0].GetStatusCode())
	require.Len(t, auditEntries(t, f.audit, "automation_resend"), 1)
}

type scanDone struct{ LibraryID string }

func (scanDone) EventName() string { return "library.scan.completed" }
