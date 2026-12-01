package grpcapi

import (
	"context"
	"errors"
	"testing"
	"time"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	"github.com/eveyproject/evey/internal/adapters/driving/grpcapi/interceptors"
	appcatalog "github.com/eveyproject/evey/internal/app/catalog"
	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/metadata"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// sagaParts is the stored catalog of these tests: films 11 and 12.
type sagaParts struct{}

func (sagaParts) PartsByTmdbIDs(_ context.Context, ids []int) (map[int]library.CollectionPart, error) {
	released := time.Date(1999, time.March, 31, 0, 0, 0, 0, time.UTC)
	out := map[int]library.CollectionPart{}
	for _, id := range ids {
		if id == 11 || id == 12 {
			out[id] = library.CollectionPart{TmdbID: id, Title: "Saga film", ReleaseDate: &released, PosterURL: "https://image.tmdb.org/t/p/w500/p.jpg"}
		}
	}
	return out, nil
}

type twoAutomations struct{}

func (twoAutomations) CountForApprovedRequest(context.Context, mediarequest.MediaType, string) (int, error) {
	return 2, nil
}

func newMissingHandler() (*adminMediaRequestHandler, *fakeMediaRequestRepo, *sharedfakes.FakeEventBus) {
	repo := newFakeMediaRequestRepo()
	bus := sharedfakes.NewFakeEventBus()
	// Requests disabled for users: the administrator's own are not gated.
	svc := appmediarequest.NewService(repo, newFakeMediaRequestAccess(false), nil, bus).
		WithPartLookup(sagaParts{}).WithApprovedAutomations(twoAutomations{})
	return &adminMediaRequestHandler{svc: svc}, repo, bus
}

func missing(mediaType string, ids ...int32) []*eveyv1.MissingRequestItem {
	out := make([]*eveyv1.MissingRequestItem, len(ids))
	for i, id := range ids {
		out[i] = &eveyv1.MissingRequestItem{MediaType: mediaType, TmdbId: id}
	}
	return out
}

func TestAdminMediaRequestHandler_MissingRequests_AreAdminOnly(t *testing.T) {
	roles := interceptors.DefaultRBACConfig().MethodRoles
	assert.Equal(t, interceptors.RoleAdmin, roles["/evey.v1.AdminMediaRequestService/PreviewMissingRequests"])
	assert.Equal(t, interceptors.RoleAdmin, roles["/evey.v1.AdminMediaRequestService/CreateApprovedRequests"])

	h, repo, _ := newMissingHandler()
	_, err := h.CreateApprovedRequests(context.Background(), &eveyv1.CreateApprovedRequestsRequest{Items: missing("movie", 11)})
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
	_, err = h.PreviewMissingRequests(context.Background(), &eveyv1.PreviewMissingRequestsRequest{Items: missing("movie", 11)})
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
	assert.Empty(t, repo.byID)
}

func TestAdminMediaRequestHandler_PreviewMissingRequests(t *testing.T) {
	h, repo, _ := newMissingHandler()
	now := time.Now()
	repo.seed(&mediarequest.Request{ID: "req-other", ProfileID: "profile-2", UserID: "user-2", MediaType: mediarequest.MediaTypeMovie,
		Provider: "tmdb", ProviderID: "12", Title: "Saga film", Status: mediarequest.StatusPending, CreatedAt: now, UpdatedAt: now})

	resp, err := h.PreviewMissingRequests(ctxWithClaims("admin-1", "profile-admin", true),
		&eveyv1.PreviewMissingRequestsRequest{Items: missing("movie", 11, 12, 99)})
	require.NoError(t, err)
	assert.Equal(t, int32(2), resp.MatchingAutomations)
	require.Len(t, resp.Items, 3)
	assert.Equal(t, "ok", resp.Items[0].State)
	assert.Equal(t, "Saga film", resp.Items[0].Title)
	assert.Equal(t, int32(1999), resp.Items[0].Year)
	assert.Equal(t, "https://image.tmdb.org/t/p/w500/p.jpg", resp.Items[0].PosterUrl)
	assert.Equal(t, "already_requested", resp.Items[1].State)
	assert.Equal(t, "unknown", resp.Items[2].State)
	assert.Empty(t, resp.Items[2].Title)
	assert.Len(t, repo.byID, 1, "a preview writes nothing")
}

func TestAdminMediaRequestHandler_CreateApprovedRequests(t *testing.T) {
	h, repo, bus := newMissingHandler()
	resp, err := h.CreateApprovedRequests(ctxWithClaims("admin-1", "profile-admin", true),
		&eveyv1.CreateApprovedRequestsRequest{Items: missing("movie", 11, 99)})
	require.NoError(t, err)
	require.Len(t, resp.Requested, 1)
	assert.Equal(t, int32(11), resp.Requested[0].TmdbId)
	require.Len(t, resp.Skipped, 1)
	assert.Equal(t, "unknown", resp.Skipped[0].Reason)
	assert.Empty(t, resp.Failed)

	stored := repo.byID[resp.Requested[0].RequestId]
	require.NotNil(t, stored)
	assert.Equal(t, mediarequest.StatusApproved, stored.Status)
	assert.Equal(t, "profile-admin", string(stored.ProfileID))
	assert.Equal(t, "admin-1", stored.UserID)
	assert.Equal(t, "profile-admin", string(stored.AnsweredBy))
	require.Len(t, bus.PublishedEvents(), 1)
	answered, ok := bus.PublishedEvents()[0].(mediarequest.RequestAnswered)
	require.True(t, ok)
	assert.True(t, answered.Quiet)
}

func TestAdminMediaRequestHandler_MissingRequests_RefuseSeriesAndOversizedLists(t *testing.T) {
	h, repo, _ := newMissingHandler()
	ctx := ctxWithClaims("admin-1", "profile-admin", true)
	tooMany := make([]int32, 51)
	for i := range tooMany {
		tooMany[i] = int32(i + 1)
	}
	cases := map[string][]*eveyv1.MissingRequestItem{
		"a series":     append(missing("movie", 11), missing("tv", 1399)...),
		"51 items":     missing("movie", tooMany...),
		"no item":      nil,
		"no tmdb id":   missing("movie", 0),
		"unknown type": missing("book", 3),
	}
	for name, items := range cases {
		_, err := h.CreateApprovedRequests(ctx, &eveyv1.CreateApprovedRequestsRequest{Items: items})
		assert.Equal(t, codes.InvalidArgument, status.Code(err), "create, %s", name)
		_, err = h.PreviewMissingRequests(ctx, &eveyv1.PreviewMissingRequestsRequest{Items: items})
		assert.Equal(t, codes.InvalidArgument, status.Code(err), "preview, %s", name)
	}
	assert.Empty(t, repo.byID, "a refused list creates nothing, not even the film beside the series")

	fifty := tooMany[:50]
	resp, err := h.PreviewMissingRequests(ctx, &eveyv1.PreviewMissingRequestsRequest{Items: missing("movie", fifty...)})
	require.NoError(t, err)
	assert.Len(t, resp.Items, 50)
}

type downSource struct{}

func (downSource) Name() string { return "tmdb" }
func (downSource) Search(context.Context, string, *int, string) ([]metadata.MetadataResult, error) {
	return nil, nil
}

func (downSource) GetByProviderID(context.Context, string, string) (*metadata.MetadataResult, error) {
	return nil, errors.New("connection refused")
}

// A source that is down reads lookup_failed on the wire, in the preview and
// as the reason an item was skipped, and never unknown.
func TestAdminMediaRequestHandler_MissingRequests_ASourceDownIsLookupFailed(t *testing.T) {
	repo := newFakeMediaRequestRepo()
	svc := appmediarequest.NewService(repo, newFakeMediaRequestAccess(false), []metadata.MetadataProvider{downSource{}}, sharedfakes.NewFakeEventBus()).
		WithPartLookup(sagaParts{})
	h := &adminMediaRequestHandler{svc: svc}
	ctx := ctxWithClaims("admin-1", "profile-admin", true)

	prev, err := h.PreviewMissingRequests(ctx, &eveyv1.PreviewMissingRequestsRequest{Items: missing("movie", 11, 99)})
	require.NoError(t, err)
	require.Len(t, prev.Items, 2)
	assert.Equal(t, "ok", prev.Items[0].State)
	assert.Equal(t, "lookup_failed", prev.Items[1].State)

	resp, err := h.CreateApprovedRequests(ctx, &eveyv1.CreateApprovedRequestsRequest{Items: missing("movie", 11, 99)})
	require.NoError(t, err)
	require.Len(t, resp.Requested, 1)
	require.Len(t, resp.Skipped, 1)
	assert.Equal(t, "lookup_failed", resp.Skipped[0].Reason)
}

// The administrator's own request for a film that arrived and left the
// library again is reopened: same id, approved, one quiet answer.
func TestAdminMediaRequestHandler_CreateApprovedRequests_ReopensAnArrivedRequest(t *testing.T) {
	h, repo, bus := newMissingHandler()
	now := time.Now()
	repo.seed(&mediarequest.Request{ID: "req-old", ProfileID: "profile-admin", UserID: "admin-1", MediaType: mediarequest.MediaTypeMovie,
		Provider: "tmdb", ProviderID: "11", Title: "Saga film", Status: mediarequest.StatusAvailable, CreatedAt: now, UpdatedAt: now, AvailableAt: &now, MediaItemID: "mi-gone"})
	ctx := ctxWithClaims("admin-1", "profile-admin", true)

	prev, err := h.PreviewMissingRequests(ctx, &eveyv1.PreviewMissingRequestsRequest{Items: missing("movie", 11)})
	require.NoError(t, err)
	assert.Equal(t, "ok", prev.Items[0].State)

	resp, err := h.CreateApprovedRequests(ctx, &eveyv1.CreateApprovedRequestsRequest{Items: missing("movie", 11)})
	require.NoError(t, err)
	require.Len(t, resp.Requested, 1)
	assert.Equal(t, "req-old", resp.Requested[0].RequestId)
	assert.Empty(t, resp.Skipped)
	assert.Len(t, repo.byID, 1)
	assert.Equal(t, mediarequest.StatusApproved, repo.byID["req-old"].Status)
	require.Len(t, bus.PublishedEvents(), 1)
}

// The gaps say, per missing film, whether a request is open for it: the
// status alone, nothing of who asked.
func TestGetCatalogGaps_MarksRequestedFilms(t *testing.T) {
	repo := newFakeMediaRequestRepo()
	now := time.Now()
	seed := func(id, tmdb string, st mediarequest.Status) {
		repo.seed(&mediarequest.Request{ID: id, ProfileID: "profile-2", UserID: "user-2", MediaType: mediarequest.MediaTypeMovie,
			Provider: "tmdb", ProviderID: tmdb, Title: "x", Status: st, CreatedAt: now, UpdatedAt: now})
	}
	seed("r1", "1", mediarequest.StatusPending)
	seed("r2", "2", mediarequest.StatusApproved)
	seed("r3", "3", mediarequest.StatusLater)
	seed("r4", "4", mediarequest.StatusRejected)
	seed("r5", "5", mediarequest.StatusAvailable)
	h := &libraryHandler{requests: appmediarequest.NewService(repo, newFakeMediaRequestAccess(true), nil, sharedfakes.NewFakeEventBus())}

	var parts []library.CollectionPart
	for id := 1; id <= 6; id++ {
		parts = append(parts, library.CollectionPart{TmdbID: id, Title: "film"})
	}
	out := catalogGapsToProto(appcatalog.Gaps{Sagas: []appcatalog.SagaGaps{{CollectionID: "c", Missing: parts}}})
	h.markRequested(context.Background(), out)

	got := map[int32]string{}
	for _, p := range out.Sagas[0].Missing {
		got[p.TmdbId] = p.RequestStatus
	}
	assert.Equal(t, map[int32]string{1: "pending", 2: "approved", 3: "pending", 4: "none", 5: "none", 6: "none"}, got)

	// Without the request service every film reads none, never empty.
	bare := catalogGapsToProto(appcatalog.Gaps{Sagas: []appcatalog.SagaGaps{{CollectionID: "c", Missing: parts[:1]}}})
	(&libraryHandler{}).markRequested(context.Background(), bare)
	assert.Equal(t, "none", bare.Sagas[0].Missing[0].RequestStatus)
}
