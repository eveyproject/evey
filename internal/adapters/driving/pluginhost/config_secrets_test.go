package pluginhost

import (
	"testing"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	"github.com/eveyproject/evey/internal/domain/library"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func testSecretBox(t *testing.T) *appsecrets.Service {
	t.Helper()
	k, err := secretbox.GenerateKey()
	require.NoError(t, err)
	ring, err := secretbox.NewKeyring([]secretbox.Key{k})
	require.NoError(t, err)
	return appsecrets.New(secretbox.LoadResult{Keyring: ring})
}

var secretSchema = map[string]any{
	"token": map[string]any{"type": "password"},
	"url":   map[string]any{"type": "string"},
}

// The plugin reads its own secret field in clear, while the store keeps it
// encrypted; a plugin's write to a secret field is stored encrypted too.
func TestHostConfigSecretFieldsEncryptedAtRest(t *testing.T) {
	box := testSecretBox(t)
	sealed, err := box.Seal(secretbox.PluginConfigAAD("plg-1", "token"), "s3cret-token")
	require.NoError(t, err)
	store := &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{
		"plg-1": {ID: "plg-1", ConfigSchema: secretSchema, Config: map[string]any{"token": sealed, "url": "http://x"}},
	}}
	h := NewHostServer(&fakeMediaQuerier{items: map[string]*library.MediaItem{}}, store, &fakeEventBus{}, &fakePluginLogger{}, nil).WithSecretBox(box)
	ctx := ctxWithPluginID("plg-1")

	resp, err := h.GetConfig(ctx, &pluginv1.GetConfigRequest{Key: "token"})
	require.NoError(t, err)
	assert.True(t, resp.Found)
	assert.Equal(t, "s3cret-token", resp.Value)

	_, err = h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "token", Value: "rotated"})
	require.NoError(t, err)
	got := store.plugins["plg-1"].Config["token"].(string)
	require.True(t, secretbox.IsSealed(got), "secret field stored in clear: %q", got)
	assert.NotContains(t, got, "rotated")
	resp, err = h.GetConfig(ctx, &pluginv1.GetConfigRequest{Key: "token"})
	require.NoError(t, err)
	assert.Equal(t, "rotated", resp.Value)

	// A field the schema does not mark secret stays as written.
	_, err = h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "url", Value: "http://y"})
	require.NoError(t, err)
	assert.Equal(t, "http://y", store.plugins["plg-1"].Config["url"])
}

// A secret the server cannot decrypt reads as unset, and without a key a
// plugin's secret write is refused rather than stored in clear.
func TestHostConfigSecretDegraded(t *testing.T) {
	other := testSecretBox(t)
	sealed, err := other.Seal(secretbox.PluginConfigAAD("plg-1", "token"), "lost")
	require.NoError(t, err)
	store := &fakeConfigStore{plugins: map[string]*plugindomain.Plugin{
		"plg-1": {ID: "plg-1", ConfigSchema: secretSchema, Config: map[string]any{"token": sealed}},
	}}
	h := NewHostServer(&fakeMediaQuerier{items: map[string]*library.MediaItem{}}, store, &fakeEventBus{}, &fakePluginLogger{}, nil).WithSecretBox(testSecretBox(t))
	ctx := ctxWithPluginID("plg-1")
	resp, err := h.GetConfig(ctx, &pluginv1.GetConfigRequest{Key: "token"})
	require.NoError(t, err)
	assert.False(t, resp.Found)

	noKey := appsecrets.New(secretbox.LoadResult{Err: secretbox.ErrMalformedKeyFile})
	h = NewHostServer(&fakeMediaQuerier{items: map[string]*library.MediaItem{}}, store, &fakeEventBus{}, &fakePluginLogger{}, nil).WithSecretBox(noKey)
	_, err = h.SetConfig(ctx, &pluginv1.SetConfigRequest{Key: "token", Value: "plain"})
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.Equal(t, sealed, store.plugins["plg-1"].Config["token"], "refused write must leave the stored value")
}
