package grpcapi

import (
	"context"
	"errors"
	"log/slog"
	"time"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	applibrary "github.com/eveyproject/evey/internal/app/library"
	appmedia "github.com/eveyproject/evey/internal/app/media"
	appmetadata "github.com/eveyproject/evey/internal/app/metadata"
	appuser "github.com/eveyproject/evey/internal/app/user"
	"github.com/eveyproject/evey/internal/domain/shared"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"google.golang.org/grpc/codes"
)

type shareHandler struct {
	eveyv1.UnimplementedShareServiceServer
	svc        *appmedia.ShareService
	libQuery   *applibrary.QueryService
	userAccess *appuser.AccessService
	translator *eveyi18n.Translator
	// overrides puts the admin's title corrections over the shared items'
	// titles, as on the title page. Optional.
	overrides *appmetadata.QueryService
}

func (h *shareHandler) CreateShareLink(ctx context.Context, req *eveyv1.CreateShareLinkRequest) (*eveyv1.CreateShareLinkResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.share.CreateShareLink")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}

	item, err := h.libQuery.GetMediaItem(ctx, req.MediaItemId)
	if err != nil || item == nil {
		return nil, h.translator.TranslatedError(ctx, codes.NotFound, "errors.media.not_found")
	}
	if ok, _ := h.checkLibraryAccess(ctx, string(item.LibraryID)); !ok {
		return nil, h.translator.TranslatedError(ctx, codes.NotFound, "errors.media.not_found")
	}

	durationHours := int(req.DurationHours)
	if durationHours <= 0 {
		durationHours = 48
	}

	var maxViews *int
	if req.MaxViews != nil {
		v := int(*req.MaxViews)
		maxViews = &v
	}

	link, err := h.svc.Create(ctx, req.MediaItemId, claims.UserID, time.Duration(durationHours)*time.Hour, maxViews)
	if err != nil {
		return nil, internalError(ctx, "create share link", err)
	}

	resp := &eveyv1.CreateShareLinkResponse{
		Id:        link.ID,
		Token:     link.Token,
		MediaId:   string(link.MediaItemID),
		ExpiresAt: toTimestamppb(link.ExpiresAt),
		Url:       shareDownloadURL(link.Token),
	}
	if link.MaxViews != nil {
		v := int32(*link.MaxViews)
		resp.MaxViews = &v
	}
	return resp, nil
}

// shareDownloadURL is the public, unauthenticated download path a share link
// resolves to. Served by the HTTP layer (shareDownloadHandler).
func shareDownloadURL(token string) string {
	return "/api/v1/share/" + token + "/download"
}

func (h *shareHandler) ListShareLinks(ctx context.Context, _ *eveyv1.ListShareLinksRequest) (*eveyv1.ListShareLinksResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.share.ListShareLinks")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}

	var links []*shared.ShareLink
	if claims.IsAdmin {
		links, err = h.svc.ListAll(ctx)
	} else {
		links, err = h.svc.List(ctx, claims.UserID)
	}
	if err != nil {
		return nil, internalError(ctx, "list share links", err)
	}
	titles := h.shareLinkTitles(ctx, claims.IsAdmin, links)
	resp := &eveyv1.ListShareLinksResponse{}
	for _, l := range links {
		item := &eveyv1.ShareLinkProto{
			Id:          l.ID,
			Token:       l.Token,
			MediaItemId: string(l.MediaItemID),
			CreatedBy:   string(l.CreatedBy),
			ExpiresAt:   toTimestamppb(l.ExpiresAt),
			ViewCount:   int32(l.ViewCount),
			Url:         shareDownloadURL(l.Token),
			MediaTitle:  titles[string(l.MediaItemID)],
		}
		if l.MaxViews != nil {
			v := int32(*l.MaxViews)
			item.MaxViews = &v
		}
		resp.Items = append(resp.Items, item)
	}
	return resp, nil
}

// shareLinkTitles reads the titles of the shared items in one batch, in the
// viewer's language and with the admin's corrections, so the list does not cost
// the client one item request per link. A title is left out when its library is
// no longer visible to a non-admin caller: the link is theirs, the title is not.
// Best-effort: a failed lookup leaves every title empty, the list still answers.
func (h *shareHandler) shareLinkTitles(ctx context.Context, isAdmin bool, links []*shared.ShareLink) map[string]string {
	if h.libQuery == nil || len(links) == 0 {
		return nil
	}
	ids := make([]string, 0, len(links))
	seen := make(map[string]bool, len(links))
	for _, l := range links {
		id := string(l.MediaItemID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	items, err := h.libQuery.GetMediaItemsByIDs(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "list share links: titles", slog.Int("ids", len(ids)), slog.Any("err", err))
		return nil
	}
	// A nil service must reach overlayItems as a nil interface, not a typed nil.
	var overrides mediaItemOverrideSource
	if h.overrides != nil {
		overrides = h.overrides
	}
	overlayItems(ctx, h.libQuery, overrides, items)
	access := make(map[string]bool)
	titles := make(map[string]string, len(items))
	for _, it := range items {
		if it == nil {
			continue
		}
		if !isAdmin {
			lib := string(it.LibraryID)
			ok, seenLib := access[lib]
			if !seenLib {
				var aerr error
				ok, aerr = h.checkLibraryAccess(ctx, lib)
				if aerr != nil {
					slog.WarnContext(ctx, "list share links: library access", slog.String("library_id", lib), slog.Any("err", aerr))
					ok = false
				}
				access[lib] = ok
			}
			if !ok {
				continue
			}
		}
		titles[string(it.ID)] = it.Title
	}
	return titles
}

func (h *shareHandler) RevokeShareLink(ctx context.Context, req *eveyv1.RevokeShareLinkRequest) (*eveyv1.RevokeShareLinkResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.share.RevokeShareLink")
	defer span.End()
	claims, err := requireClaims(ctx)
	if err != nil {
		return nil, err
	}

	link, err := h.svc.GetByID(ctx, req.Id)
	if err != nil || link == nil {
		return nil, h.translator.TranslatedError(ctx, codes.NotFound, "errors.share.not_found")
	}
	if !claims.IsAdmin && string(link.CreatedBy) != claims.UserID {
		// NotFound, not PermissionDenied: don't confirm a share link exists to a
		// non-owner who guessed its ID (matches the not-found response above).
		return nil, h.translator.TranslatedError(ctx, codes.NotFound, "errors.share.not_found")
	}

	if err := h.svc.Revoke(ctx, req.Id); err != nil {
		// The link exists and the caller is authorised. A genuine not-found here
		// (already revoked) is fine, but any other failure means the revoke did
		// NOT take effect - the link is still live. Reporting NotFound would
		// falsely tell the admin a leaked link is gone; surface the real failure.
		if errors.Is(err, shared.ErrNotFound) {
			return nil, h.translator.TranslatedError(ctx, codes.NotFound, "errors.share.not_found")
		}
		return nil, internalError(ctx, "revoke share link", err)
	}
	return &eveyv1.RevokeShareLinkResponse{}, nil
}

func (h *shareHandler) ValidateShareLink(ctx context.Context, req *eveyv1.ValidateShareLinkRequest) (*eveyv1.ValidateShareLinkResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "grpc.share.ValidateShareLink")
	defer span.End()
	// Peek, not Validate: this RPC only describes the link (the RBAC table
	// classifies it as harmless metadata, callable by any authenticated user).
	// Spending a view here let anyone exhaust a maxViews=1 link before its
	// recipient opened it. The view is consumed by the download route alone.
	link, err := h.svc.Peek(ctx, req.Token)
	if err != nil {
		if errors.Is(err, appmedia.ErrShareExpired) || errors.Is(err, appmedia.ErrShareViewLimit) {
			return nil, h.translator.TranslatedError(ctx, codes.Unavailable, "errors.share.exhausted")
		}
		return nil, h.translator.TranslatedError(ctx, codes.NotFound, "errors.share.not_found")
	}

	item, err := h.libQuery.GetMediaItem(ctx, string(link.MediaItemID))
	if err != nil || item == nil {
		return nil, h.translator.TranslatedError(ctx, codes.NotFound, "errors.media.not_found")
	}

	var durationMs int64
	if item.File != nil {
		durationMs = item.File.Duration.Milliseconds()
	}
	return &eveyv1.ValidateShareLinkResponse{
		MediaId:    string(item.ID),
		Title:      item.Title,
		MediaType:  string(item.Type),
		DurationMs: durationMs,
		// Share links resolve to a public download (no auth), not a stream:
		// the old /media/{id}/stream URL required a login the recipient lacks.
		StreamUrl: shareDownloadURL(req.Token),
	}, nil
}

func (h *shareHandler) checkLibraryAccess(ctx context.Context, libraryID string) (bool, error) {
	// The caller treats false as "deny" (NotFound).
	return libraryAccessDecision(ctx, h.userAccess, libraryID, "shareHandler.checkLibraryAccess")
}
