package interceptors_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/eveyproject/evey/internal/adapters/driving/grpcapi/interceptors"
	"github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/domain/user/fakes"
	"github.com/eveyproject/evey/internal/pkg/auth"
)

var qoeSessionMethods = []string{
	"/evey.v1.QoESessionService/ListQoESessions",
	"/evey.v1.QoESessionService/GetQoESession",
}

func callQoE(t *testing.T, ic grpc.UnaryServerInterceptor, ctx context.Context, method string) (bool, error) {
	t.Helper()
	reached := false
	_, err := ic(ctx, nil, &grpc.UnaryServerInfo{FullMethod: method},
		func(context.Context, any) (any, error) { reached = true; return nil, nil })
	return reached, err
}

// The per-session QoE methods take qoe:read and nothing else: not the admin
// scopes, not a legacy key without scopes.
func TestAPIKey_QoESessionsNeedTheirOwnScope(t *testing.T) {
	for _, method := range qoeSessionMethods {
		ok := adminOwnedKeyInterceptor(t, "evey_qoe", []string{auth.ScopeQoERead})
		reached, err := callQoE(t, ok, ctxWithAPIKey("evey_qoe"), method)
		require.NoError(t, err, method)
		assert.True(t, reached, method)

		for name, perms := range map[string][]string{
			"legacy":        nil,
			"admin:read":    {auth.ScopeAdminRead},
			"playback:read": {auth.ScopePlaybackRead},
			"everything else": {auth.ScopeMediaRead, auth.ScopeMediaWrite, auth.ScopeAdminWrite,
				auth.ScopeUsersRead, auth.ScopeUsersWrite, auth.ScopePlaybackWrite},
		} {
			ic := adminOwnedKeyInterceptor(t, "evey_other", perms)
			reached, err := callQoE(t, ic, ctxWithAPIKey("evey_other"), method)
			require.Error(t, err, "%s with %s", method, name)
			assert.Equal(t, codes.PermissionDenied, status.Code(err), "%s with %s", method, name)
			assert.False(t, reached, "%s with %s", method, name)
		}
	}
}

// The scope does not lift the admin requirement: a key owned by a user who is
// not an administrator is refused even with qoe:read, and so is that user's
// session token.
func TestQoESessions_AdminOnly(t *testing.T) {
	apiKeys := fakes.NewFakeAPIKeyRepository()
	users := fakes.NewFakeUserRepository()
	require.NoError(t, apiKeys.Create(context.Background(), &user.APIKeyModel{
		ID: "ak-u", UserID: "usr-plain", KeyHash: apiKeyHash("evey_plain_qoe"), Name: "plain", Permissions: []string{auth.ScopeQoERead},
	}))
	require.NoError(t, users.Create(context.Background(), &user.User{ID: "usr-plain", Username: "plain", Enabled: true}))
	ic := interceptors.NewAuthInterceptor(fakes.NewFakeTokenGenerator()).WithAPIKeys(apiKeys, users).Unary()
	for _, method := range qoeSessionMethods {
		reached, err := callQoE(t, ic, ctxWithAPIKey("evey_plain_qoe"), method)
		require.Error(t, err, method)
		assert.Equal(t, codes.PermissionDenied, status.Code(err), method)
		assert.False(t, reached, method)
	}
}

// A key that no longer exists (revoked: the row is deleted) is not a key.
func TestQoESessions_RevokedKeyUnauthenticated(t *testing.T) {
	apiKeys := fakes.NewFakeAPIKeyRepository()
	users := fakes.NewFakeUserRepository()
	require.NoError(t, apiKeys.Create(context.Background(), &user.APIKeyModel{
		ID: "ak-r", UserID: "usr-root", KeyHash: apiKeyHash("evey_revoked"), Name: "r", Permissions: []string{auth.ScopeQoERead},
	}))
	require.NoError(t, users.Create(context.Background(), &user.User{ID: "usr-root", Username: "root", IsAdmin: true, Enabled: true}))
	ic := interceptors.NewAuthInterceptor(fakes.NewFakeTokenGenerator()).WithAPIKeys(apiKeys, users).Unary()
	reached, err := callQoE(t, ic, ctxWithAPIKey("evey_revoked"), qoeSessionMethods[0])
	require.NoError(t, err)
	require.True(t, reached)

	require.NoError(t, apiKeys.Delete(context.Background(), "ak-r"))
	reached, err = callQoE(t, ic, ctxWithAPIKey("evey_revoked"), qoeSessionMethods[0])
	require.Error(t, err)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
	assert.False(t, reached)
}
