package grpcapi

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appactivity "github.com/eveyproject/evey/internal/app/activity"
	applibrary "github.com/eveyproject/evey/internal/app/library"
	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	appuser "github.com/eveyproject/evey/internal/app/user"
	"github.com/eveyproject/evey/internal/domain/activity"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/shared"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"google.golang.org/grpc/codes"
)

// mediaRequestHandler is the requester-facing surface. Every operation is
// scoped to the caller's own profile/user from the JWT claims - request bodies
// never carry a profile id, so there is no IDOR surface.
type mediaRequestHandler struct {
	eveyv1.UnimplementedMediaRequestServiceServer
	svc        *appmediarequest.Service
	fulfiller  *appmediarequest.Fulfiller // nil: no progress shown
	libQuery   *applibrary.QueryService
	userAccess *appuser.AccessService
	userQuery  *appuser.QueryService
	translator *eveyi18n.Translator
}

// hideUnreachableMatches clears InLibrary / MediaItemID on candidates whose
// matched library item the caller cannot see. The repo join matches provider
// ids with no library or parental filter, so left alone it tells a restricted
// user that a title exists and hands them its id. A gated profile (library
// grants or an enforced parental filter) keeps the flag only for items that
// resolve, sit in an allowed library and pass the parental rating; an
// ungated caller gets the candidates unchanged.
func (h *mediaRequestHandler) hideUnreachableMatches(ctx context.Context, cands []appmediarequest.Candidate) {
	allowedIDs := allowedLibraryIDsFor(ctx, h.userAccess)
	pf := resolveParentalFilterFromUserQuery(ctx, h.userQuery)
	if allowedIDs == nil && !pf.enforced() {
		return
	}
	ids := make([]string, 0, len(cands))
	for _, c := range cands {
		if c.InLibrary && c.MediaItemID != "" {
			ids = append(ids, c.MediaItemID)
		}
	}
	if len(ids) == 0 {
		return
	}
	byID := map[string]*library.MediaItem{}
	if h.libQuery != nil {
		byID = fetchItemMap(ctx, h.libQuery.GetMediaItemsByIDs, ids)
	}
	for i := range cands {
		if !cands[i].InLibrary {
			continue
		}
		mi := byID[cands[i].MediaItemID]
		if mi == nil ||
			(allowedIDs != nil && !slices.Contains(allowedIDs, string(mi.LibraryID))) ||
			mediaItemBlockedByParental(pf, mi) {
			cands[i].InLibrary = false
			cands[i].MediaItemID = ""
		}
	}
}

// mediaItemVisible is the single-item form of hideUnreachableMatches: whether
// the caller's libraries and parental rating let them see this item. An
// ungated caller sees everything; a gated one sees nothing it cannot resolve.
func (h *mediaRequestHandler) mediaItemVisible(ctx context.Context, mediaItemID string) bool {
	allowedIDs := allowedLibraryIDsFor(ctx, h.userAccess)
	pf := resolveParentalFilterFromUserQuery(ctx, h.userQuery)
	if allowedIDs == nil && !pf.enforced() {
		return true
	}
	if h.libQuery == nil {
		return false
	}
	mi := fetchItemMap(ctx, h.libQuery.GetMediaItemsByIDs, []string{mediaItemID})[mediaItemID]
	return mi != nil &&
		(allowedIDs == nil || slices.Contains(allowedIDs, string(mi.LibraryID))) &&
		!mediaItemBlockedByParental(pf, mi)
}

func (h *mediaRequestHandler) SearchTitles(ctx context.Context, req *eveyv1.SearchTitlesRequest) (*eveyv1.SearchTitlesResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.SearchTitles")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	mediaType := mediarequest.MediaType(req.MediaType)
	if !mediaType.IsValid() {
		return nil, h.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.request.invalid_media_type")
	}
	var year *int
	if req.Year > 0 {
		y := int(req.Year)
		year = &y
	}
	candidates, err := h.svc.SearchTitles(ctx, claims.UserID, mediaType, req.Query, year)
	if err != nil {
		return nil, mapMediaRequestError(ctx, h.translator, "search titles", err)
	}
	h.hideUnreachableMatches(ctx, candidates)
	resp := &eveyv1.SearchTitlesResponse{}
	for _, c := range candidates {
		tc := &eveyv1.TitleCandidate{
			Provider:    c.Provider,
			ProviderId:  c.ProviderID,
			Title:       c.Title,
			PosterUrl:   c.PosterURL,
			Overview:    c.Overview,
			InLibrary:   c.InLibrary,
			MediaItemId: c.MediaItemID,
		}
		if c.Year != nil {
			tc.Year = int32(*c.Year)
		}
		if c.ReleaseDate != nil {
			tc.ReleaseDate = c.ReleaseDate.Format(dateOnly)
		}
		if c.Rating != nil {
			tc.Rating = *c.Rating
		}
		resp.Results = append(resp.Results, tc)
	}
	return resp, nil
}

func (h *mediaRequestHandler) CreateRequest(ctx context.Context, req *eveyv1.CreateRequestRequest) (*eveyv1.MediaRequestProto, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.CreateRequest")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	in := appmediarequest.CreateInput{
		MediaType:  mediarequest.MediaType(req.MediaType),
		Provider:   req.Provider,
		ProviderID: req.ProviderId,
		Title:      req.Title,
		PosterURL:  req.PosterUrl,
		Overview:   req.Overview,
	}
	if req.Year > 0 {
		y := int(req.Year)
		in.Year = &y
	}
	// A malformed date is dropped rather than refused: it is decoration the
	// client copied from a search result, not something the requester typed.
	if d, parseErr := time.Parse(dateOnly, req.ReleaseDate); parseErr == nil {
		in.ReleaseDate = &d
	}
	if req.Rating > 0 {
		r := req.Rating
		in.Rating = &r
	}
	in.HeldVisible = h.mediaItemVisible
	created, err := h.svc.CreateRequest(ctx, shared.ProfileID(claims.ProfileID), claims.UserID, in)
	if err != nil {
		return nil, mapMediaRequestError(ctx, h.translator, "create request", err)
	}
	return toMediaRequestProto(created, ""), nil
}

func (h *mediaRequestHandler) ListMyRequests(ctx context.Context, req *eveyv1.ListMyRequestsRequest) (*eveyv1.ListMyRequestsResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.ListMyRequests")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	limit, offset := clampLimitOffset(req.Limit, req.Offset, 50)
	reqs, err := h.svc.ListMyRequests(ctx, claims.ProfileID, limit, offset)
	if err != nil {
		return nil, internalError(ctx, "list my requests", err)
	}
	resp := &eveyv1.ListMyRequestsResponse{}
	hand := fulfillmentsOf(ctx, h.fulfiller, reqs)
	for _, r := range reqs {
		resp.Items = append(resp.Items, withProgress(toMediaRequestProto(r, ""), r, hand[r.ID]))
	}
	return resp, nil
}

func (h *mediaRequestHandler) GetRequestPolicy(ctx context.Context, _ *eveyv1.GetRequestPolicyRequest) (*eveyv1.GetRequestPolicyResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.GetRequestPolicy")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	can, err := h.svc.CanRequest(ctx, claims.UserID)
	if err != nil {
		return nil, internalError(ctx, "get request policy", err)
	}
	return &eveyv1.GetRequestPolicyResponse{CanRequest: can}, nil
}

// adminMediaRequestHandler is the operator moderation surface. Admin gating is
// enforced by the RBAC interceptor (MethodRoles) ahead of these handlers.
type adminMediaRequestHandler struct {
	eveyv1.UnimplementedAdminMediaRequestServiceServer
	svc         *appmediarequest.Service
	fulfiller   *appmediarequest.Fulfiller // nil: hand-over fields empty, its RPCs Unavailable
	userQuery   *appuser.QueryService
	activitySvc *appactivity.CommandService
	translator  *eveyi18n.Translator
}

// missingItems reads the items of a preview or a creation. Series are named
// in the refusal: a client that sends one must learn it is not built yet,
// not that its request was malformed.
func (h *adminMediaRequestHandler) missingItems(ctx context.Context, in []*eveyv1.MissingRequestItem) ([]appmediarequest.MissingItem, error) {
	if len(in) == 0 || len(in) > appmediarequest.MaxMissingItems {
		return nil, h.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.request.missing_items_invalid")
	}
	out := make([]appmediarequest.MissingItem, 0, len(in))
	for _, it := range in {
		out = append(out, appmediarequest.MissingItem{MediaType: mediarequest.MediaType(it.GetMediaType()), TmdbID: int(it.GetTmdbId())})
	}
	return out, nil
}

func (h *adminMediaRequestHandler) mapMissingError(ctx context.Context, op string, err error) error {
	switch {
	case errors.Is(err, appmediarequest.ErrMissingUnsupportedType):
		return h.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.request.missing_movies_only")
	case errors.Is(err, appmediarequest.ErrMissingInvalidItems):
		return h.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.request.missing_items_invalid")
	}
	return internalError(ctx, op, err)
}

func (h *adminMediaRequestHandler) PreviewMissingRequests(ctx context.Context, req *eveyv1.PreviewMissingRequestsRequest) (*eveyv1.PreviewMissingRequestsResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.PreviewMissingRequests")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	items, err := h.missingItems(ctx, req.GetItems())
	if err != nil {
		return nil, err
	}
	previews, matching, err := h.svc.PreviewMissing(ctx, claims.UserID, items)
	if err != nil {
		return nil, h.mapMissingError(ctx, "preview missing requests", err)
	}
	resp := &eveyv1.PreviewMissingRequestsResponse{MatchingAutomations: int32(matching)}
	for _, p := range previews {
		resp.Items = append(resp.Items, &eveyv1.MissingRequestPreview{
			MediaType: string(p.MediaType), TmdbId: int32(p.TmdbID), Title: p.Title, Year: int32(p.Year),
			PosterUrl: p.PosterURL, State: string(p.State),
		})
	}
	return resp, nil
}

func (h *adminMediaRequestHandler) CreateApprovedRequests(ctx context.Context, req *eveyv1.CreateApprovedRequestsRequest) (*eveyv1.CreateApprovedRequestsResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.CreateApprovedRequests")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	items, err := h.missingItems(ctx, req.GetItems())
	if err != nil {
		return nil, err
	}
	out, err := h.svc.CreateApproved(ctx, shared.ProfileID(claims.ProfileID), claims.UserID, items)
	if err != nil {
		return nil, h.mapMissingError(ctx, "create approved requests", err)
	}
	resp := &eveyv1.CreateApprovedRequestsResponse{}
	ids := make([]string, 0, len(out.Requested))
	for _, r := range out.Requested {
		ids = append(ids, r.RequestID)
		resp.Requested = append(resp.Requested, &eveyv1.ApprovedRequestCreated{MediaType: string(r.MediaType), TmdbId: int32(r.TmdbID), RequestId: r.RequestID})
	}
	for _, sk := range out.Skipped {
		resp.Skipped = append(resp.Skipped, &eveyv1.ApprovedRequestSkipped{MediaType: string(sk.MediaType), TmdbId: int32(sk.TmdbID), Reason: string(sk.Reason)})
	}
	for _, f := range out.Failed {
		resp.Failed = append(resp.Failed, &eveyv1.ApprovedRequestFailed{MediaType: string(f.MediaType), TmdbId: int32(f.TmdbID), Message: f.Message})
	}
	if len(ids) > 0 {
		recordAudit(context.WithoutCancel(ctx), h.activitySvc, claims.UserID, "create_approved_media_requests", "media_request", nil,
			map[string]any{"request_ids": ids, "requested": len(out.Requested), "skipped": len(out.Skipped), "failed": len(out.Failed)})
	}
	return resp, nil
}

func (h *adminMediaRequestHandler) ListRequests(ctx context.Context, req *eveyv1.AdminListRequestsRequest) (*eveyv1.AdminListRequestsResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.ListRequests")
	defer span.End()
	var statuses []mediarequest.Status
	for _, s := range req.Statuses {
		st := mediarequest.Status(s)
		if st.IsValid() {
			statuses = append(statuses, st)
		}
	}
	limit, offset := clampLimitOffset(req.Limit, req.Offset, 100)
	reqs, err := h.svc.ListAll(ctx, statuses, limit, offset)
	if err != nil {
		return nil, internalError(ctx, "list requests", err)
	}
	names := h.requesterNames(ctx, reqs)
	resp := &eveyv1.AdminListRequestsResponse{}
	hand := fulfillmentsOf(ctx, h.fulfiller, reqs)
	pluginNames := map[string]string{}
	for _, r := range reqs {
		resp.Items = append(resp.Items, h.withHandOver(ctx, withAutomationOutcome(toMediaRequestProto(r, names[r.UserID]), r), r, hand[r.ID], pluginNames))
	}
	return resp, nil
}

// requesterNames resolves userID -> display name for the moderation view,
// best-effort (a missing name never fails the listing).
func (h *adminMediaRequestHandler) requesterNames(ctx context.Context, reqs []*mediarequest.Request) map[string]string {
	names := make(map[string]string)
	if h.userQuery == nil {
		return names
	}
	for _, r := range reqs {
		if _, seen := names[r.UserID]; seen {
			continue
		}
		if u, err := h.userQuery.GetUserByID(ctx, r.UserID); err == nil && u != nil {
			names[r.UserID] = u.Username
		}
	}
	return names
}

func (h *adminMediaRequestHandler) AnswerRequest(ctx context.Context, req *eveyv1.AnswerRequestRequest) (*eveyv1.MediaRequestProto, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.AnswerRequest")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}
	st := mediarequest.Status(req.Status)
	if !st.IsAnswer() {
		return nil, h.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.request.invalid_status")
	}
	answered, err := h.svc.Answer(ctx, req.Id, st, req.Note, shared.ProfileID(claims.ProfileID))
	if err != nil {
		return nil, mapMediaRequestError(ctx, h.translator, "answer request", err)
	}
	return h.adminView(ctx, answered), nil
}

// adminView is one request as the moderation view shows it.
func (h *adminMediaRequestHandler) adminView(ctx context.Context, r *mediarequest.Request) *eveyv1.MediaRequestProto {
	hand := fulfillmentsOf(ctx, h.fulfiller, []*mediarequest.Request{r})
	return h.withHandOver(ctx, withAutomationOutcome(toMediaRequestProto(r, ""), r), r, hand[r.ID], map[string]string{})
}

// withHandOver adds, for the admin view, the hand-over to the plugin and
// what the plugin reported. names caches plugin names across a listing.
func (h *adminMediaRequestHandler) withHandOver(ctx context.Context, p *eveyv1.MediaRequestProto, r *mediarequest.Request, f *mediarequest.Fulfillment, names map[string]string) *eveyv1.MediaRequestProto {
	if f == nil {
		return p
	}
	name, ok := names[f.PluginID]
	if !ok {
		name = h.fulfiller.PluginName(ctx, f.PluginID)
		names[f.PluginID] = name
	}
	p.FulfillmentState = string(f.State)
	p.FulfillmentPluginName = name
	p.FulfillmentExternalRef = f.ExternalRef
	p.FulfillmentMessage = f.AnswerMessage
	p.FulfillmentError = f.Error
	p.FulfillmentSentAt = toTimestamppbPtr(f.SentAt)
	return withProgress(p, r, f)
}

// fulfillmentsOf reads the hand-overs of a page of requests; nil when the
// fulfiller is not wired.
func fulfillmentsOf(ctx context.Context, f *appmediarequest.Fulfiller, reqs []*mediarequest.Request) map[string]*mediarequest.Fulfillment {
	if f == nil || len(reqs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(reqs))
	for _, r := range reqs {
		ids = append(ids, r.ID)
	}
	return f.Fulfillments(ctx, ids)
}

// withProgress adds what the plugin reported, while the request is approved:
// once the title arrived, or the answer changed, the report no longer
// describes it.
func withProgress(p *eveyv1.MediaRequestProto, r *mediarequest.Request, f *mediarequest.Fulfillment) *eveyv1.MediaRequestProto {
	if f == nil || r.Status != mediarequest.StatusApproved || f.ProgressStatus == "" {
		return p
	}
	p.ProgressStatus = string(f.ProgressStatus)
	p.Progress = int32(f.Progress)
	p.ProgressMessage = f.ProgressMessage
	p.ProgressAt = toTimestamppbPtr(f.ProgressAt)
	return p
}

func (h *adminMediaRequestHandler) fulfillerSettings(ctx context.Context) (*eveyv1.FulfillerSettings, error) {
	st, err := h.fulfiller.Settings(ctx)
	if err != nil {
		return nil, internalError(ctx, "get fulfiller settings", err)
	}
	out := &eveyv1.FulfillerSettings{PluginId: st.PluginID, Demo: st.Demo}
	for _, c := range st.Candidates {
		out.Candidates = append(out.Candidates, &eveyv1.FulfillerCandidate{Id: c.ID, Name: c.Name, Enabled: c.Enabled, Running: c.Running})
	}
	return out, nil
}

func (h *adminMediaRequestHandler) GetFulfillerSettings(ctx context.Context, _ *eveyv1.GetFulfillerSettingsRequest) (*eveyv1.FulfillerSettings, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.GetFulfillerSettings")
	defer span.End()
	if h.fulfiller == nil {
		return nil, h.translator.TranslatedError(ctx, codes.Unavailable, "errors.request.fulfiller_unavailable")
	}
	return h.fulfillerSettings(ctx)
}

func (h *adminMediaRequestHandler) SetFulfiller(ctx context.Context, req *eveyv1.SetFulfillerRequest) (*eveyv1.FulfillerSettings, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.SetFulfiller")
	defer span.End()
	if h.fulfiller == nil {
		return nil, h.translator.TranslatedError(ctx, codes.Unavailable, "errors.request.fulfiller_unavailable")
	}
	if err := h.fulfiller.SetPlugin(ctx, req.GetPluginId()); err != nil {
		return nil, h.mapFulfillError(ctx, "set fulfiller", err)
	}
	h.auditFulfiller(ctx, "set_request_fulfiller", "server_config", "", map[string]any{"plugin_id": req.GetPluginId()})
	return h.fulfillerSettings(ctx)
}

func (h *adminMediaRequestHandler) ResendFulfillment(ctx context.Context, req *eveyv1.ResendFulfillmentRequest) (*eveyv1.MediaRequestProto, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.ResendFulfillment")
	defer span.End()
	if h.fulfiller == nil {
		return nil, h.translator.TranslatedError(ctx, codes.Unavailable, "errors.request.fulfiller_unavailable")
	}
	if err := h.fulfiller.Resend(ctx, req.GetId()); err != nil {
		return nil, h.mapFulfillError(ctx, "resend fulfillment", err)
	}
	h.auditFulfiller(ctx, "resend_request_fulfillment", "media_request", req.GetId(), nil)
	return h.reread(ctx, req.GetId())
}

func (h *adminMediaRequestHandler) ConfirmFulfillment(ctx context.Context, req *eveyv1.ConfirmFulfillmentRequest) (*eveyv1.MediaRequestProto, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.ConfirmFulfillment")
	defer span.End()
	if h.fulfiller == nil {
		return nil, h.translator.TranslatedError(ctx, codes.Unavailable, "errors.request.fulfiller_unavailable")
	}
	if err := h.fulfiller.Confirm(ctx, req.GetId()); err != nil {
		return nil, h.mapFulfillError(ctx, "confirm fulfillment", err)
	}
	h.auditFulfiller(ctx, "confirm_request_fulfillment", "media_request", req.GetId(), nil)
	return h.reread(ctx, req.GetId())
}

func (h *adminMediaRequestHandler) reread(ctx context.Context, id string) (*eveyv1.MediaRequestProto, error) {
	r, err := h.svc.Get(ctx, id)
	if err != nil {
		return nil, mapMediaRequestError(ctx, h.translator, "get request", err)
	}
	return h.adminView(ctx, r), nil
}

// auditFulfiller records an administrator's decision on the hand-over.
func (h *adminMediaRequestHandler) auditFulfiller(ctx context.Context, action, resourceType, resourceID string, details map[string]any) {
	if h.activitySvc == nil {
		return
	}
	e := &activity.AuditLogEntry{Action: action, ResourceType: resourceType, Details: details}
	if resourceID != "" {
		e.ResourceID = &resourceID
	}
	if claims, err := requireClaims(ctx); err == nil {
		e.UserID = shared.UserID(claims.UserID)
		e.ProfileID = shared.ProfileID(claims.ProfileID)
	}
	if err := h.activitySvc.CreateAuditEntry(ctx, e); err != nil {
		slog.WarnContext(ctx, "audit log failed", slog.String("action", action), slog.Any("err", err))
	}
}

func (h *adminMediaRequestHandler) mapFulfillError(ctx context.Context, op string, err error) error {
	switch {
	case errors.Is(err, appmediarequest.ErrFulfillerDemo):
		return h.translator.TranslatedError(ctx, codes.PermissionDenied, "errors.request.fulfiller_demo")
	case errors.Is(err, appmediarequest.ErrNotFulfiller):
		return h.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.request.not_fulfiller")
	case errors.Is(err, appmediarequest.ErrNoFulfiller):
		return h.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.request.no_fulfiller")
	case errors.Is(err, appmediarequest.ErrRequestNotApproved):
		return h.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.request.not_approved")
	case errors.Is(err, mediarequest.ErrNotResendable), errors.Is(err, mediarequest.ErrNotUncertain), errors.Is(err, mediarequest.ErrFulfillmentNotFound):
		return h.translator.TranslatedError(ctx, codes.FailedPrecondition, "errors.request.fulfillment_state")
	}
	return mapMediaRequestError(ctx, h.translator, op, err)
}

func (h *adminMediaRequestHandler) GetAccessSettings(ctx context.Context, _ *eveyv1.GetAccessSettingsRequest) (*eveyv1.GetAccessSettingsResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.GetAccessSettings")
	defer span.End()
	settings, err := h.svc.GetAccessSettings(ctx)
	if err != nil {
		return nil, internalError(ctx, "get access settings", err)
	}
	resp := &eveyv1.GetAccessSettingsResponse{DefaultEnabled: settings.DefaultEnabled}
	for userID, enabled := range settings.Overrides {
		ov := &eveyv1.UserAccessOverride{UserId: userID, Enabled: enabled}
		if h.userQuery != nil {
			if u, err := h.userQuery.GetUserByID(ctx, userID); err == nil && u != nil {
				ov.Username = u.Username
			}
		}
		resp.Overrides = append(resp.Overrides, ov)
	}
	return resp, nil
}

func (h *adminMediaRequestHandler) SetAccessDefault(ctx context.Context, req *eveyv1.SetAccessDefaultRequest) (*eveyv1.SetAccessDefaultResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.SetAccessDefault")
	defer span.End()
	if err := h.svc.SetDefault(ctx, req.Enabled); err != nil {
		return nil, internalError(ctx, "set access default", err)
	}
	return &eveyv1.SetAccessDefaultResponse{}, nil
}

func (h *adminMediaRequestHandler) SetUserAccess(ctx context.Context, req *eveyv1.SetUserAccessRequest) (*eveyv1.SetUserAccessResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.mediarequest.admin.SetUserAccess")
	defer span.End()
	if req.UserId == "" {
		return nil, h.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.user.id_required")
	}
	var mode appmediarequest.AccessMode
	switch req.Mode {
	case eveyv1.AccessMode_ACCESS_MODE_ENABLED:
		mode = appmediarequest.AccessEnabled
	case eveyv1.AccessMode_ACCESS_MODE_DISABLED:
		mode = appmediarequest.AccessDisabled
	case eveyv1.AccessMode_ACCESS_MODE_DEFAULT:
		mode = appmediarequest.AccessDefault
	default:
		return nil, h.translator.TranslatedError(ctx, codes.InvalidArgument, "errors.request.invalid_access_mode")
	}
	if err := h.svc.SetUserAccess(ctx, req.UserId, mode); err != nil {
		return nil, internalError(ctx, "set user access", err)
	}
	return &eveyv1.SetUserAccessResponse{}, nil
}

// toMediaRequestProto maps a domain request to its proto form. requesterName is
// set only on the admin moderation view (empty otherwise).
func toMediaRequestProto(r *mediarequest.Request, requesterName string) *eveyv1.MediaRequestProto {
	p := &eveyv1.MediaRequestProto{
		Id:            r.ID,
		ProfileId:     string(r.ProfileID),
		UserId:        r.UserID,
		MediaType:     string(r.MediaType),
		Provider:      r.Provider,
		ProviderId:    r.ProviderID,
		Title:         r.Title,
		PosterUrl:     r.PosterURL,
		Status:        string(r.Status),
		AdminNote:     r.AdminNote,
		AnsweredBy:    string(r.AnsweredBy),
		CreatedAt:     toTimestamppb(r.CreatedAt),
		UpdatedAt:     toTimestamppb(r.UpdatedAt),
		AnsweredAt:    toTimestamppbPtr(r.AnsweredAt),
		RequesterName: requesterName,
		Overview:      r.Overview,
	}
	if r.Year != nil {
		p.Year = int32(*r.Year)
	}
	if r.ReleaseDate != nil {
		p.ReleaseDate = r.ReleaseDate.Format(dateOnly)
	}
	if r.Rating != nil {
		p.Rating = *r.Rating
	}
	p.AvailableAt = toTimestamppbPtr(r.AvailableAt)
	return p
}

// withAutomationOutcome adds, for the admin view only, the automation the
// request was last sent to and its answer.
func withAutomationOutcome(p *eveyv1.MediaRequestProto, r *mediarequest.Request) *eveyv1.MediaRequestProto {
	p.AutomationId = r.AutomationID
	p.AutomationName = r.AutomationName
	p.AutomationStatusCode = int32(r.AutomationStatusCode)
	p.AutomationError = r.AutomationError
	p.AutomationSentAt = toTimestamppbPtr(r.AutomationSentAt)
	return p
}

// dateOnly is the wire form of a release date: the provider's own format,
// unambiguous and sortable, without inventing a time of day.
const dateOnly = "2006-01-02"

// mapMediaRequestError translates domain errors to gRPC status codes.
func mapMediaRequestError(ctx context.Context, tr *eveyi18n.Translator, op string, err error) error {
	switch {
	case errors.Is(err, mediarequest.ErrDisabled):
		return tr.TranslatedError(ctx, codes.PermissionDenied, "errors.request.disabled")
	case errors.Is(err, mediarequest.ErrDuplicate):
		return tr.TranslatedError(ctx, codes.AlreadyExists, "errors.request.duplicate")
	case errors.Is(err, mediarequest.ErrAlreadyHeld):
		return tr.TranslatedError(ctx, codes.AlreadyExists, "errors.request.already_held")
	case errors.Is(err, mediarequest.ErrNotFound):
		return tr.TranslatedError(ctx, codes.NotFound, "errors.request.not_found")
	case errors.Is(err, mediarequest.ErrProviderMismatch):
		return tr.TranslatedError(ctx, codes.InvalidArgument, "errors.request.provider_mismatch")
	default:
		return internalError(ctx, op, err)
	}
}
