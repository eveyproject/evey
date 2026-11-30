package interceptors

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	authpkg "github.com/eveyproject/evey/internal/pkg/auth"
)

// A plugin's own token (the JWT its iframe or bridge carries) must never
// reach the import's writing RPCs: the plugin would pick whose profiles its
// source server's history lands in. Through the real chain: the plugin token
// interceptor, then the auth interceptor on the built-in policy, with a token
// minted by an administrator's session.
func TestPluginTokenCannotWriteTheHistoryImport(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	gen := authpkg.NewJWTGenerator(key, time.Hour)
	raw, _, _, err := gen.GeneratePluginToken("u-admin", "plg-import", "prf-admin", []string{"media:read"}, time.Hour)
	require.NoError(t, err)

	tokens := NewPluginTokenInterceptor(gen).Unary()
	auth := NewAuthInterceptor(gen).WithRBAC(DefaultRBACConfig()).Unary()
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+raw))

	for _, method := range []string{
		"/evey.v1.AdminPluginService/SetHistoryImportMapping",
		"/evey.v1.AdminPluginService/ApplyHistoryImport",
		"/evey.v1.AdminPluginService/StartHistoryImportPreview",
		"/evey.v1.AdminPluginService/DiscardHistoryImportPreview",
		"/evey.v1.AdminPluginService/GetHistoryImportMapping",
	} {
		called := false
		info := &grpc.UnaryServerInfo{FullMethod: method}
		_, err := tokens(ctx, nil, info, func(ctx context.Context, req any) (any, error) {
			require.NotNil(t, PluginClaimsFromContext(ctx), "the token is read as a plugin token")
			return auth(ctx, req, info, func(context.Context, any) (any, error) {
				called = true
				return nil, nil
			})
		})
		assert.Equal(t, codes.PermissionDenied, status.Code(err), method)
		assert.False(t, called, "%s: the handler must not run", method)
	}
}
