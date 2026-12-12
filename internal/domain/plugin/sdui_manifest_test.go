package plugin_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/plugin"
)

func sduiManifest(surfaces ...string) plugin.PluginManifest {
	m := plugin.PluginManifest{Name: "native", Kind: plugin.KindPlugin, Version: "1.0.0", Entrypoint: "node main.js"}
	for _, s := range surfaces {
		m.Sdui = append(m.Sdui, plugin.SduiSurface{Slot: s})
	}
	return m
}

func TestPluginManifest_Validate_Sdui(t *testing.T) {
	t.Parallel()

	t.Run("every sdui slot is accepted, with no web_root", func(t *testing.T) {
		t.Parallel()
		m := sduiManifest("home.section", "home.hero", "library.sidebar", "media.detail.sidebar", "sidebar.bottom")
		require.NoError(t, m.Validate())
	})

	t.Run("a slot that needs a frame is refused", func(t *testing.T) {
		t.Parallel()
		for _, slot := range []string{"player.overlay", "settings.user.appearance", "admin.nav", "admin.plugin.config"} {
			m := sduiManifest(slot)
			require.EqualError(t, m.Validate(), `manifest: sdui slot "`+slot+`" not allowed`)
		}
	})

	t.Run("an unknown slot is refused", func(t *testing.T) {
		t.Parallel()
		m := sduiManifest("admin.users")
		require.EqualError(t, m.Validate(), `manifest: sdui slot "admin.users" not allowed`)
	})

	t.Run("a slot declared twice is refused", func(t *testing.T) {
		t.Parallel()
		m := sduiManifest("home.section", "home.section")
		require.EqualError(t, m.Validate(), `manifest: sdui slot "home.section" declared twice`)
	})

	t.Run("a slot under both frontend and sdui is refused", func(t *testing.T) {
		t.Parallel()
		m := sduiManifest("home.section")
		m.WebRoot = "ui"
		m.Frontend = []plugin.FrontModule{{Slot: "home.section", Src: "ui/front.js"}}
		require.EqualError(t, m.Validate(), `manifest: slot "home.section" is declared under both frontend and sdui`)
	})

	t.Run("a frame in one slot and a native surface in another is accepted", func(t *testing.T) {
		t.Parallel()
		m := sduiManifest("media.detail.sidebar")
		m.WebRoot = "ui"
		m.Frontend = []plugin.FrontModule{{Slot: "home.section", Src: "ui/front.js"}}
		require.NoError(t, m.Validate())
	})

	t.Run("a theme has no backend to answer", func(t *testing.T) {
		t.Parallel()
		m := plugin.PluginManifest{Name: "skin", Kind: plugin.KindTheme, Version: "1.0.0", Sdui: []plugin.SduiSurface{{Slot: "home.section"}}}
		require.EqualError(t, m.Validate(), "manifest: sdui needs a backend (kind: plugin)")
	})
}

// Every SDUI slot is a slot a plugin may mount in at all.
func TestSduiSlots_AreAllowedSlots(t *testing.T) {
	t.Parallel()
	require.NotEmpty(t, plugin.SduiSlots)
	for slot := range plugin.SduiSlots {
		assert.True(t, plugin.IsSlotAllowed(slot), slot)
		assert.True(t, plugin.IsSduiSlot(slot), slot)
	}
	assert.False(t, plugin.IsSduiSlot("player.overlay"))
}

func TestNewPluginFromManifest_KeepsSduiSurfaces(t *testing.T) {
	t.Parallel()
	m := sduiManifest("home.section", "media.detail.sidebar")
	p, err := plugin.NewPluginFromManifest("plg-1", "hash", &m)
	require.NoError(t, err)
	assert.True(t, p.HasSduiSlot("home.section"))
	assert.True(t, p.HasSduiSlot("media.detail.sidebar"))
	assert.False(t, p.HasSduiSlot("home.hero"))
}

func TestSlotNames(t *testing.T) {
	t.Parallel()
	got := plugin.SlotNames(
		[]plugin.FrontModule{{Slot: "admin.nav", Src: "a.js"}},
		[]plugin.SduiSurface{{Slot: "home.section"}},
	)
	assert.Equal(t, []string{"admin.nav", "sdui:home.section"}, got)
}
