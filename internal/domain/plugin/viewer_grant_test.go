package plugin_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/plugin"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func TestViewerGrants_ResolvesForItsPluginOnly(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	g := plugin.NewViewerGrants(clock.now)
	token, _, err := g.Issue("plg-1", "user-1", "profile-1", 10*time.Second)
	require.NoError(t, err)

	user, profile, err := g.Resolve("plg-1", token)
	require.NoError(t, err)
	assert.Equal(t, []string{"user-1", "profile-1"}, []string{user, profile})

	_, _, err = g.Resolve("plg-2", token)
	require.ErrorIs(t, err, plugin.ErrViewerGrantInvalid, "another plugin cannot use the grant")
	_, _, err = g.Resolve("plg-1", "made-up")
	require.ErrorIs(t, err, plugin.ErrViewerGrantInvalid)
	_, _, err = g.Resolve("plg-1", "")
	assert.ErrorIs(t, err, plugin.ErrViewerGrantInvalid)
}

func TestViewerGrants_LapsesAfterItsTimeOrOnRevoke(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	g := plugin.NewViewerGrants(clock.now)
	lapsing, _, err := g.Issue("plg-1", "user-1", "", 10*time.Second)
	require.NoError(t, err)
	revoked, revoke, err := g.Issue("plg-1", "user-1", "", 10*time.Second)
	require.NoError(t, err)
	assert.NotEqual(t, lapsing, revoked)

	revoke()
	_, _, err = g.Resolve("plg-1", revoked)
	require.ErrorIs(t, err, plugin.ErrViewerGrantInvalid, "revoked as soon as the plugin has answered")

	clock.t = clock.t.Add(10 * time.Second)
	_, _, err = g.Resolve("plg-1", lapsing)
	assert.ErrorIs(t, err, plugin.ErrViewerGrantInvalid, "lapsed")
}

func TestViewerGrants_NeedAPluginAndAUser(t *testing.T) {
	g := plugin.NewViewerGrants(time.Now)
	_, _, err := g.Issue("plg-1", "", "profile-1", time.Second)
	require.Error(t, err)
	_, _, err = g.Issue("", "user-1", "", time.Second)
	assert.Error(t, err)
}
