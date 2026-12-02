package grpcapi

import (
	"context"
	"errors"

	otelcodes "go.opentelemetry.io/otel/codes"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	appuser "github.com/eveyproject/evey/internal/app/user"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// pluginLanDestinations is the LAN grant service
// (*appplugin.LanDestinationService).
type pluginLanDestinations interface {
	List(ctx context.Context, pluginID string) (*appplugin.LanList, error)
	Get(ctx context.Context, pluginID, sourceID string) (*appplugin.LanView, error)
	Probe(ctx context.Context, pluginID, rawURL string) (*appplugin.LanProbeResult, error)
	Set(ctx context.Context, in appplugin.LanSetInput) (*appplugin.LanSetResult, error)
}

// lanUserNames resolves a granting admin's name (*appuser.QueryService).
type lanUserNames interface {
	GetUserByID(ctx context.Context, id string) (*user.User, error)
}

// lanDestinationsOrNil keeps an absent service a true nil interface.
func lanDestinationsOrNil(s *appplugin.LanDestinationService) pluginLanDestinations {
	if s == nil {
		return nil
	}
	return s
}

func lanUserNamesOrNil(q *appuser.QueryService) lanUserNames {
	if q == nil {
		return nil
	}
	return q
}

func (d *adminPluginHandler) ListPluginLanDestinations(ctx context.Context, req *eveyv1.ListPluginLanDestinationsRequest) (*eveyv1.ListPluginLanDestinationsResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.ListPluginLanDestinations")
	defer span.End()
	if _, err := requireClaims(ctx); err != nil {
		return nil, err
	}
	if d.lanDestinations == nil {
		return nil, d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.system_disabled")
	}
	if req.GetPluginId() == "" {
		return nil, d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.id_required")
	}
	list, err := d.lanDestinations.List(ctx, req.GetPluginId())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.pluginLanError(ctx, "list plugin lan destinations", err)
	}
	out := &eveyv1.ListPluginLanDestinationsResponse{
		PermissionDeclared: list.PermissionDeclared,
		Destinations:       make([]*eveyv1.PluginLanDestination, 0, len(list.Sources)),
	}
	for _, v := range list.Sources {
		out.Destinations = append(out.Destinations, d.lanDestinationProto(ctx, req.GetPluginId(), v))
	}
	return out, nil
}

func (d *adminPluginHandler) GetPluginLanDestination(ctx context.Context, req *eveyv1.GetPluginLanDestinationRequest) (*eveyv1.PluginLanDestination, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.GetPluginLanDestination")
	defer span.End()
	if _, err := requireClaims(ctx); err != nil {
		return nil, err
	}
	if d.lanDestinations == nil {
		return nil, d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.system_disabled")
	}
	if req.GetPluginId() == "" {
		return nil, d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.id_required")
	}
	view, err := d.lanDestinations.Get(ctx, req.GetPluginId(), req.GetSourceId())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.pluginLanError(ctx, "get plugin lan destination", err)
	}
	return d.lanDestinationProto(ctx, req.GetPluginId(), view), nil
}

func (d *adminPluginHandler) ProbePluginLanDestination(ctx context.Context, req *eveyv1.ProbePluginLanDestinationRequest) (*eveyv1.PluginLanDestinationProbe, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.ProbePluginLanDestination")
	defer span.End()
	if _, err := requireClaims(ctx); err != nil {
		return nil, err
	}
	if err := d.requireEnabled(ctx); err != nil {
		return nil, err
	}
	if d.lanDestinations == nil {
		return nil, d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.system_disabled")
	}
	if req.GetPluginId() == "" {
		return nil, d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.id_required")
	}
	res, err := d.lanDestinations.Probe(ctx, req.GetPluginId(), req.GetUrl())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.pluginLanError(ctx, "probe plugin lan destination", err)
	}
	out := &eveyv1.PluginLanDestinationProbe{
		Scheme:            res.Scheme,
		Host:              res.Host,
		Port:              int32(res.Port),
		BasePath:          res.BasePath,
		ResolvedIp:        res.ResolvedIP,
		DynamicResolution: res.Dynamic,
		PlainHttp:         res.PlainHTTP,
		Reachable:         res.Reachable,
		CertSha256:        res.CertSHA256,
		CertSubject:       res.CertSubject,
		Error:             res.Error,
	}
	if !res.CertNotAfter.IsZero() {
		out.CertNotAfter = timestamppb.New(res.CertNotAfter)
	}
	return out, nil
}

func (d *adminPluginHandler) SetPluginLanDestination(ctx context.Context, req *eveyv1.SetPluginLanDestinationRequest) (*eveyv1.PluginLanDestination, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.admin.SetPluginLanDestination")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	if enErr := d.requireEnabled(ctx); enErr != nil {
		return nil, enErr
	}
	if d.lanDestinations == nil {
		return nil, d.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.plugin.system_disabled")
	}
	if req.GetPluginId() == "" {
		return nil, d.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.plugin.id_required")
	}
	res, err := d.lanDestinations.Set(ctx, appplugin.LanSetInput{
		PluginID:            req.GetPluginId(),
		SourceID:            req.GetSourceId(),
		Label:               req.GetLabel(),
		ServerKind:          req.GetServerKind(),
		Revoke:              req.GetRevoke(),
		URL:                 req.GetUrl(),
		InjectMode:          req.GetInjectMode(),
		InjectName:          req.GetInjectName(),
		InjectTemplate:      req.GetInjectValueTemplate(),
		Secret:              req.GetSecret(),
		ConfirmedIP:         req.GetConfirmedIp(),
		ConfirmedCertSHA256: req.GetConfirmedCertSha256(),
		ActorID:             claims.UserID,
	})
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, d.pluginLanError(ctx, "set plugin lan destination", err)
	}
	switch res.Action {
	case appplugin.LanActionGrant:
		d.auditPlugin(ctx, "plugin_lan_grant", req.GetPluginId(), appplugin.LanAuditDetails(res.Current))
	case appplugin.LanActionChange:
		details := appplugin.LanAuditDetails(res.Current)
		details["previous"] = appplugin.LanAuditDetails(res.Previous)
		d.auditPlugin(ctx, "plugin_lan_change", req.GetPluginId(), details)
	case appplugin.LanActionRevoke:
		d.auditPlugin(ctx, "plugin_lan_revoke", req.GetPluginId(), appplugin.LanAuditDetails(res.Previous))
	}
	if res.Current == nil {
		// Revoked (or nothing to revoke): the source is no more.
		out := &eveyv1.PluginLanDestination{PluginId: req.GetPluginId(), SourceId: req.GetSourceId()}
		if list, lerr := d.lanDestinations.List(ctx, req.GetPluginId()); lerr == nil {
			out.PermissionDeclared = list.PermissionDeclared
		}
		return out, nil
	}
	view, err := d.lanDestinations.Get(ctx, req.GetPluginId(), res.Current.SourceID)
	if err != nil {
		return nil, d.pluginLanError(ctx, "get plugin lan destination", err)
	}
	return d.lanDestinationProto(ctx, req.GetPluginId(), view), nil
}

// pluginLanError maps the LAN grant refusals; none carries the key.
func (d *adminPluginHandler) pluginLanError(ctx context.Context, op string, err error) error {
	keys := []struct {
		target error
		code   codes.Code
		key    string
	}{
		{appplugin.ErrPluginNotFound, codes.NotFound, "errors.plugin.not_found"},
		{appplugin.ErrLanPermissionMissing, codes.FailedPrecondition, "errors.plugin.lan_permission_missing"},
		{appplugin.ErrLanInvalidURL, codes.InvalidArgument, "errors.plugin.lan_invalid_url"},
		{appplugin.ErrLanAddressRefused, codes.InvalidArgument, "errors.plugin.lan_address_refused"},
		{appplugin.ErrLanResolveFailed, codes.FailedPrecondition, "errors.plugin.lan_resolve_failed"},
		{appplugin.ErrLanIPChanged, codes.FailedPrecondition, "errors.plugin.lan_ip_changed"},
		{appplugin.ErrLanCertChanged, codes.FailedPrecondition, "errors.plugin.lan_cert_changed"},
		{appplugin.ErrLanUnreachable, codes.FailedPrecondition, "errors.plugin.lan_unreachable"},
		{appplugin.ErrLanInvalidInject, codes.InvalidArgument, "errors.plugin.lan_invalid_inject"},
		{appplugin.ErrLanInvalidTemplate, codes.InvalidArgument, "errors.plugin.lan_invalid_template"},
		{appplugin.ErrLanSecretRequired, codes.InvalidArgument, "errors.plugin.lan_secret_required"},
		{appplugin.ErrLanSecretInvalid, codes.InvalidArgument, "errors.plugin.lan_secret_invalid"},
		{appplugin.ErrLanInvalidLabel, codes.InvalidArgument, "errors.plugin.lan_invalid_label"},
		{appplugin.ErrLanLabelTaken, codes.InvalidArgument, "errors.plugin.lan_label_taken"},
		{appplugin.ErrLanInvalidServerKind, codes.InvalidArgument, "errors.plugin.lan_invalid_server_kind"},
		{appplugin.ErrLanSourceNotFound, codes.NotFound, "errors.plugin.lan_source_not_found"},
		{appplugin.ErrLanSourceRequired, codes.InvalidArgument, "errors.plugin.lan_source_required"},
		{appplugin.ErrLanTooManySources, codes.InvalidArgument, "errors.plugin.lan_too_many_sources"},
		{shared.ErrSecretKeyUnavailable, codes.FailedPrecondition, "errors.secrets.key_unavailable"},
	}
	for _, k := range keys {
		if errors.Is(err, k.target) {
			return d.translator.TranslatedError(ctx, k.code, k.key)
		}
	}
	return internalError(ctx, op, err)
}

// lanDestinationProto renders a grant for the admin page: whether a key is
// set, never the key.
func (d *adminPluginHandler) lanDestinationProto(ctx context.Context, pluginID string, v *appplugin.LanView) *eveyv1.PluginLanDestination {
	out := &eveyv1.PluginLanDestination{PluginId: pluginID, PermissionDeclared: v.PermissionDeclared}
	dest := v.Destination
	if dest == nil {
		return out
	}
	out.Granted = true
	out.SourceId = dest.SourceID
	out.Label = dest.Label
	out.ServerKind = dest.ServerKind
	out.Scheme = dest.Scheme
	out.Host = dest.Host
	out.Port = int32(dest.Port)
	out.BasePath = dest.BasePath
	out.PinnedIp = dest.PinnedIP
	out.DynamicResolution = dest.DynamicDNS
	out.CertSha256 = dest.CertSHA256
	out.InjectMode = dest.InjectMode
	out.InjectName = dest.InjectName
	out.InjectValueTemplate = dest.InjectTemplate
	out.HasSecret = dest.Secret != ""
	out.GrantedBy = dest.GrantedBy
	out.AddressChanged = v.AddressChanged
	out.CurrentIp = v.CurrentIP
	out.SecretNeedsReentry = v.SecretNeedsReentry
	if !dest.GrantedAt.IsZero() {
		out.GrantedAt = timestamppb.New(dest.GrantedAt)
	}
	if dest.GrantedBy != "" && d.userNames != nil {
		if u, err := d.userNames.GetUserByID(ctx, dest.GrantedBy); err == nil && u != nil {
			out.GrantedByName = u.Username
		}
	}
	return out
}
