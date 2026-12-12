package plugin

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/plugin"
)

// A native surface in a new slot is a new slot: an update that adds one
// waits for an administrator, like a new frame does. One that keeps the
// surfaces it had goes through.
func TestCheckPermissionEscalation_SduiSurface(t *testing.T) {
	existing := &plugin.Plugin{
		Kind: plugin.KindPlugin, Language: "nodejs",
		Sdui: []plugin.SduiSurface{{Slot: "home.section"}},
	}
	manifest := func(slots ...string) *plugin.PluginManifest {
		m := &plugin.PluginManifest{Kind: plugin.KindPlugin, Language: "nodejs"}
		for _, s := range slots {
			m.Sdui = append(m.Sdui, plugin.SduiSurface{Slot: s})
		}
		return m
	}

	require.NoError(t, checkPermissionEscalation(manifest("home.section"), existing))
	require.NoError(t, checkPermissionEscalation(manifest(), existing))

	err := checkPermissionEscalation(manifest("home.section", "media.detail.sidebar"), existing)
	require.ErrorIs(t, err, ErrPluginPermissionEscalation)
	require.ErrorContains(t, err, "slot:sdui:media.detail.sidebar")

	// The same slot moved from a frame to a native surface is not the
	// surface the administrator agreed to.
	framed := &plugin.Plugin{Kind: plugin.KindPlugin, Language: "nodejs", Frontend: []plugin.FrontModule{{Slot: "home.section", Src: "ui/a.js"}}}
	err = checkPermissionEscalation(manifest("home.section"), framed)
	require.ErrorIs(t, err, ErrPluginPermissionEscalation)
	require.ErrorContains(t, err, "slot:sdui:home.section")
}
