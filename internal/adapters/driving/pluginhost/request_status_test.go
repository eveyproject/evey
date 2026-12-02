package pluginhost

import (
	"context"
	"testing"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeReporter struct {
	plugin, request, status, message string
	progress                         int
	err                              error
}

func (f *fakeReporter) UpdateStatus(_ context.Context, pluginID, requestID, st string, percent int, message string) error {
	f.plugin, f.request, f.status, f.progress, f.message = pluginID, requestID, st, percent, message
	return f.err
}

// The plugin is the authenticated caller, never a field of the request; each
// refusal of the service keeps its meaning on the wire.
func TestUpdateRequestStatus(t *testing.T) {
	rep := &fakeReporter{}
	h := NewHostServer(noopMediaQuerier{}, &fakePluginStore{}, nil, nil, nil)
	req := &pluginv1.UpdateRequestStatusRequest{RequestId: "req-1", Status: "downloading", Progress: 40, Message: "half"}

	if _, err := h.UpdateRequestStatus(authCtx("plg-radarr"), req); status.Code(err) != codes.Unimplemented {
		t.Fatalf("not wired: %v", err)
	}
	h.WithRequestReporter(rep)
	if _, err := h.UpdateRequestStatus(context.Background(), req); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no plugin: %v", err)
	}
	if _, err := h.UpdateRequestStatus(authCtx("plg-radarr"), req); err != nil {
		t.Fatal(err)
	}
	if rep.plugin != "plg-radarr" || rep.request != "req-1" || rep.status != "downloading" || rep.progress != 40 || rep.message != "half" {
		t.Fatalf("reported %+v", rep)
	}
	for err, want := range map[error]codes.Code{
		appmediarequest.ErrNotEntrusted:    codes.PermissionDenied,
		appmediarequest.ErrNotFulfiller:    codes.PermissionDenied,
		appmediarequest.ErrFulfillerDemo:   codes.PermissionDenied,
		appmediarequest.ErrInvalidProgress: codes.InvalidArgument,
		appmediarequest.ErrRequestClosed:   codes.FailedPrecondition,
		context.Canceled:                   codes.Internal,
	} {
		rep.err = err
		if _, got := h.UpdateRequestStatus(authCtx("plg-radarr"), req); status.Code(got) != want {
			t.Errorf("%v: got %v, want %v", err, got, want)
		}
	}
}
