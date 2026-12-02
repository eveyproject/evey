package grpcapi

import (
	"context"
	"errors"
	"net"
	"strconv"

	otelcodes "go.opentelemetry.io/otel/codes"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	"github.com/eveyproject/evey/internal/adapters/driving/grpcapi/interceptors"
	appactivity "github.com/eveyproject/evey/internal/app/activity"
	appautomation "github.com/eveyproject/evey/internal/app/automation"
	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/domain/shared"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

type automationHandler struct {
	eveyv1.UnimplementedAutomationServiceServer
	svc         *appautomation.Service
	activitySvc *appactivity.CommandService
	translator  *eveyi18n.Translator
}

func (h *automationHandler) audit(ctx context.Context, action, id string, details map[string]any) {
	userID := ""
	if c := interceptors.ClaimsFromContext(ctx); c != nil {
		userID = c.UserID
	}
	recordAudit(ctx, h.activitySvc, userID, action, "automation", &id, details)
}

func (h *automationHandler) ListAutomationTriggers(context.Context, *eveyv1.ListAutomationTriggersRequest) (*eveyv1.ListAutomationTriggersResponse, error) {
	return &eveyv1.ListAutomationTriggersResponse{
		Triggers:         appautomation.Triggers,
		RequestVariables: automation.RequestVariables,
		CommonVariables:  automation.CommonVariables,
	}, nil
}

func (h *automationHandler) ListAutomations(ctx context.Context, _ *eveyv1.ListAutomationsRequest) (*eveyv1.ListAutomationsResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.automation.List")
	defer span.End()
	all, err := h.svc.List(ctx)
	if err != nil {
		return nil, internalError(ctx, "list automations", err)
	}
	out := &eveyv1.ListAutomationsResponse{Automations: make([]*eveyv1.Automation, 0, len(all))}
	for _, a := range all {
		out.Automations = append(out.Automations, h.toProto(ctx, a))
	}
	return out, nil
}

func (h *automationHandler) ProbeAutomationTarget(ctx context.Context, req *eveyv1.ProbeAutomationTargetRequest) (*eveyv1.AutomationTargetProbe, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.automation.Probe")
	defer span.End()
	res, err := h.svc.Probe(ctx, req.GetUrl())
	if err != nil {
		span.RecordError(err)
		return nil, h.mapError(ctx, "probe automation target", err)
	}
	out := &eveyv1.AutomationTargetProbe{
		Scheme: res.Scheme, Host: res.Host, Port: int32(res.Port), Network: res.Network,
		ResolvedIp: res.ResolvedIP, DynamicResolution: res.Dynamic, PlainHttp: res.PlainHTTP,
		Reachable: res.Reachable, CertSha256: res.CertSHA256, CertSubject: res.CertSubject, Error: res.Error,
	}
	if !res.CertNotAfter.IsZero() {
		out.CertNotAfter = timestamppb.New(res.CertNotAfter)
	}
	return out, nil
}

func (h *automationHandler) SaveAutomation(ctx context.Context, req *eveyv1.SaveAutomationRequest) (*eveyv1.Automation, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.automation.Save")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	res, err := h.svc.Save(ctx, appautomation.SaveInput{
		ID: req.GetId(), Name: req.GetName(), Enabled: req.GetEnabled(), Trigger: req.GetTrigger(),
		Filter: automation.Filter{MediaType: req.GetFilterMediaType(), LibraryID: req.GetFilterLibraryId(), UserID: req.GetFilterUserId()},
		Action: req.GetAction(), Method: req.GetMethod(), URL: req.GetUrl(), Headers: req.GetHeaders(),
		BodyTemplate: req.GetBodyTemplate(), InjectMode: req.GetInjectMode(), InjectName: req.GetInjectName(),
		InjectTemplate: req.GetInjectValueTemplate(), Secret: req.GetSecret(),
		ConfirmedIP: req.GetConfirmedIp(), ConfirmedCertSHA256: req.GetConfirmedCertSha256(), ActorID: claims.UserID,
	})
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, h.mapError(ctx, "save automation", err)
	}
	details := appautomation.AuditDetails(res.Current)
	action := "automation_create"
	if res.Action == appautomation.ActionChange {
		action = "automation_change"
		details["previous"] = appautomation.AuditDetails(res.Previous)
		details["secret_changed"] = res.Previous.Secret != res.Current.Secret
	}
	h.audit(ctx, action, res.Current.ID, details)
	return h.toProto(ctx, res.Current), nil
}

func (h *automationHandler) PreviewAutomation(ctx context.Context, req *eveyv1.SaveAutomationRequest) (*eveyv1.AutomationPreview, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.automation.Preview")
	defer span.End()
	res, err := h.svc.Preview(ctx, appautomation.SaveInput{
		ID: req.GetId(), Name: req.GetName(), Trigger: req.GetTrigger(),
		Filter: automation.Filter{MediaType: req.GetFilterMediaType(), LibraryID: req.GetFilterLibraryId(), UserID: req.GetFilterUserId()},
		Action: req.GetAction(), Method: req.GetMethod(), URL: req.GetUrl(), Headers: req.GetHeaders(),
		BodyTemplate: req.GetBodyTemplate(), InjectMode: req.GetInjectMode(), InjectName: req.GetInjectName(),
		InjectTemplate: req.GetInjectValueTemplate(),
	})
	if err != nil {
		return nil, h.mapError(ctx, "preview automation", err)
	}
	out := &eveyv1.AutomationPreview{Method: res.Method, Url: res.URL, Body: res.Body, Error: res.Error}
	for _, hd := range res.Headers {
		out.Headers = append(out.Headers, &eveyv1.AutomationPreviewHeader{Name: hd.Name, Value: hd.Value})
	}
	return out, nil
}

func (h *automationHandler) SetAutomationEnabled(ctx context.Context, req *eveyv1.SetAutomationEnabledRequest) (*eveyv1.Automation, error) {
	a, err := h.svc.SetEnabled(ctx, req.GetId(), req.GetEnabled())
	if err != nil {
		return nil, h.mapError(ctx, "enable automation", err)
	}
	h.audit(ctx, "automation_change", a.ID, map[string]any{"id": a.ID, "name": a.Name, "enabled": a.Enabled})
	return h.toProto(ctx, a), nil
}

func (h *automationHandler) DeleteAutomation(ctx context.Context, req *eveyv1.DeleteAutomationRequest) (*eveyv1.DeleteAutomationResponse, error) {
	prev, err := h.svc.Delete(ctx, req.GetId())
	if err != nil {
		return nil, h.mapError(ctx, "delete automation", err)
	}
	h.audit(ctx, "automation_delete", prev.ID, appautomation.AuditDetails(prev))
	return &eveyv1.DeleteAutomationResponse{}, nil
}

func (h *automationHandler) TestAutomation(ctx context.Context, req *eveyv1.TestAutomationRequest) (*eveyv1.TestAutomationResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.automation.Test")
	defer span.End()
	res, err := h.svc.Test(ctx, req.GetId())
	if err != nil {
		return nil, h.mapError(ctx, "test automation", err)
	}
	return &eveyv1.TestAutomationResponse{StatusCode: int32(res.StatusCode), Error: res.Error, DurationMs: res.DurationMS}, nil
}

func (h *automationHandler) ListAutomationDeliveries(ctx context.Context, req *eveyv1.ListAutomationDeliveriesRequest) (*eveyv1.ListAutomationDeliveriesResponse, error) {
	list, err := h.svc.ListDeliveries(ctx, req.GetAutomationId(), int(req.GetLimit()))
	if err != nil {
		return nil, internalError(ctx, "list automation deliveries", err)
	}
	out := &eveyv1.ListAutomationDeliveriesResponse{Deliveries: make([]*eveyv1.AutomationDelivery, 0, len(list))}
	for _, d := range list {
		out.Deliveries = append(out.Deliveries, deliveryProto(d))
	}
	return out, nil
}

func deliveryProto(d *automation.Delivery) *eveyv1.AutomationDelivery {
	return &eveyv1.AutomationDelivery{
		Id: d.ID, AutomationId: d.AutomationID, Event: d.Event, RequestId: d.RequestID, Test: d.Test,
		StatusCode: int32(d.StatusCode), Error: d.Error, SentAt: timestamppb.New(d.SentAt),
		Outcome: d.Outcome, Attempts: int32(d.Attempts), Resendable: d.Resendable,
	}
}

// ResendAutomationDelivery sends a held send again, once; audited.
func (h *automationHandler) ResendAutomationDelivery(ctx context.Context, req *eveyv1.ResendAutomationDeliveryRequest) (*eveyv1.ResendAutomationDeliveryResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.automation.Resend")
	defer span.End()
	if err := h.svc.Resend(ctx, req.GetAutomationId(), req.GetDeliveryId()); err != nil {
		return nil, h.mapError(ctx, "resend automation delivery", err)
	}
	h.audit(ctx, "automation_resend", req.GetAutomationId(), map[string]any{"id": req.GetAutomationId(), "delivery_id": req.GetDeliveryId()})
	return &eveyv1.ResendAutomationDeliveryResponse{}, nil
}

func (h *automationHandler) toProto(ctx context.Context, a *automation.Automation) *eveyv1.Automation {
	out := &eveyv1.Automation{
		Id: a.ID, Name: a.Name, Enabled: a.Enabled, Trigger: a.Trigger,
		FilterMediaType: a.Filter.MediaType, FilterLibraryId: a.Filter.LibraryID, FilterUserId: a.Filter.UserID,
		Action: a.Action, Method: a.Method,
		Url:     a.Scheme + "://" + net.JoinHostPort(a.Host, strconv.Itoa(a.Port)) + a.PathTemplate,
		Network: a.Network, PinnedIp: a.PinnedIP, DynamicResolution: a.DynamicDNS, CertSha256: a.CertSHA256,
		Headers: a.Headers, BodyTemplate: a.BodyTemplate, InjectMode: a.InjectMode, InjectName: a.InjectName,
		InjectValueTemplate: a.InjectTemplate, HasSecret: a.Secret != "",
		SecretNeedsReentry: h.svc.SecretNeedsReentry(a),
		PlainHttpLan:       a.Network == automation.NetworkLAN && a.Scheme == "http",
		CreatedAt:          timestamppb.New(a.CreatedAt), UpdatedAt: timestamppb.New(a.UpdatedAt),
	}
	if last, err := h.svc.ListDeliveries(ctx, a.ID, 1); err == nil && len(last) > 0 {
		out.LastStatusCode = int32(last[0].StatusCode)
		out.LastError = last[0].Error
		out.LastSentAt = timestamppb.New(last[0].SentAt)
		out.LastOutcome = last[0].Outcome
	}
	return out
}

// mapError maps the refusals to a translated message; none carries a key.
func (h *automationHandler) mapError(ctx context.Context, op string, err error) error {
	keys := []struct {
		target error
		code   codes.Code
		key    string
	}{
		{appautomation.ErrDemo, codes.PermissionDenied, "errors.demo.locked"},
		{appautomation.ErrNotFound, codes.NotFound, "errors.automation.not_found"},
		{appautomation.ErrNotResendable, codes.FailedPrecondition, "errors.automation.not_resendable"},
		{appautomation.ErrInvalidName, codes.InvalidArgument, "errors.automation.invalid_name"},
		{appautomation.ErrInvalidTrigger, codes.InvalidArgument, "errors.automation.invalid_trigger"},
		{appautomation.ErrInvalidFilter, codes.InvalidArgument, "errors.automation.invalid_filter"},
		{appautomation.ErrInvalidAction, codes.InvalidArgument, "errors.automation.invalid_action"},
		{appautomation.ErrInvalidMethod, codes.InvalidArgument, "errors.automation.invalid_method"},
		{appautomation.ErrInvalidHeader, codes.InvalidArgument, "errors.automation.invalid_header"},
		{appautomation.ErrInvalidBody, codes.InvalidArgument, "errors.automation.invalid_body"},
		{appautomation.ErrUnknownVariable, codes.InvalidArgument, "errors.automation.unknown_variable"},
		{appautomation.ErrInvalidInject, codes.InvalidArgument, "errors.automation.invalid_inject"},
		{appautomation.ErrInvalidTemplate, codes.InvalidArgument, "errors.automation.invalid_template"},
		{appautomation.ErrSecretRequired, codes.InvalidArgument, "errors.automation.secret_required"},
		{appautomation.ErrSecretInvalid, codes.InvalidArgument, "errors.automation.secret_invalid"},
		{appautomation.ErrTooManyAutomation, codes.InvalidArgument, "errors.automation.too_many"},
		{appautomation.ErrInvalidURL, codes.InvalidArgument, "errors.automation.invalid_url"},
		{appautomation.ErrAddressRefused, codes.InvalidArgument, "errors.automation.address_refused"},
		{appautomation.ErrResolveFailed, codes.FailedPrecondition, "errors.automation.resolve_failed"},
		{appautomation.ErrIPChanged, codes.FailedPrecondition, "errors.automation.ip_changed"},
		{appautomation.ErrCertChanged, codes.FailedPrecondition, "errors.automation.cert_changed"},
		{appautomation.ErrUnreachable, codes.FailedPrecondition, "errors.automation.unreachable"},
		{shared.ErrSecretKeyUnavailable, codes.FailedPrecondition, "errors.secrets.key_unavailable"},
	}
	for _, k := range keys {
		if errors.Is(err, k.target) {
			return h.translator.TranslatedError(ctx, k.code, k.key)
		}
	}
	return internalError(ctx, op, err)
}
