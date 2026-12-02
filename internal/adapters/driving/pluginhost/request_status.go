package pluginhost

import (
	"context"
	"errors"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// requestReporter takes a plugin's report on a media request
// (*appmediarequest.Fulfiller).
type requestReporter interface {
	UpdateStatus(ctx context.Context, pluginID, requestID, status string, percent int, message string) error
}

// WithRequestReporter wires the media request hand-over, enabling
// UpdateRequestStatus. Without it that RPC returns Unimplemented.
func (h *HostServer) WithRequestReporter(r requestReporter) *HostServer {
	h.requests = r
	return h
}

// UpdateRequestStatus is the plugin's report on a request entrusted to it.
// The plugin is the authenticated caller; the request must be one the host
// handed it, which the store checks in the same statement as the write.
func (h *HostServer) UpdateRequestStatus(ctx context.Context, req *pluginv1.UpdateRequestStatusRequest) (*pluginv1.UpdateRequestStatusResponse, error) {
	ctx, span := tracing.StartSpan(ctx, "pluginhost.UpdateRequestStatus")
	defer span.End()
	pluginID := pluginIDFromCtx(ctx)
	if pluginID == "" {
		return nil, status.Error(codes.Unauthenticated, "plugin not authenticated")
	}
	if h.requests == nil {
		return nil, status.Error(codes.Unimplemented, "UpdateRequestStatus is not available on this server")
	}
	err := h.requests.UpdateStatus(ctx, pluginID, req.GetRequestId(), req.GetStatus(), int(req.GetProgress()), req.GetMessage())
	switch {
	case err == nil:
		return &pluginv1.UpdateRequestStatusResponse{}, nil
	case errors.Is(err, appmediarequest.ErrFulfillerDemo):
		return nil, status.Error(codes.PermissionDenied, "media request plugins are locked on a demo instance")
	case errors.Is(err, appmediarequest.ErrNotFulfiller):
		return nil, status.Error(codes.PermissionDenied, "plugin does not hold the request.fulfiller capability")
	case errors.Is(err, appmediarequest.ErrInvalidProgress):
		return nil, status.Error(codes.InvalidArgument, "status must be queued, searching, downloading, imported or failed, progress 0 to 100")
	case errors.Is(err, appmediarequest.ErrNotEntrusted):
		return nil, status.Error(codes.PermissionDenied, "this request was not entrusted to this plugin")
	case errors.Is(err, appmediarequest.ErrRequestClosed):
		return nil, status.Error(codes.FailedPrecondition, "this request no longer waits for its title")
	}
	return nil, status.Error(codes.Internal, "could not store the report")
}
