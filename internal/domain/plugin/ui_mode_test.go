package plugin_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/plugin"
)

// A plugin with one slot declared both ways (home.section), one frame alone
// (player.overlay) and one native surface alone (library.sidebar).
func dualPlugin() *plugin.Plugin {
	return &plugin.Plugin{
		Frontend: []plugin.FrontModule{{Slot: "home.section", Src: "ui/home.js"}, {Slot: "player.overlay", Src: "ui/overlay.js"}},
		Sdui:     []plugin.SduiSurface{{Slot: "library.sidebar"}, {Slot: "home.section"}},
	}
}

func TestPlugin_DualSlots(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"home.section"}, dualPlugin().DualSlots())
	assert.Empty(t, (&plugin.Plugin{Sdui: []plugin.SduiSurface{{Slot: "home.section"}}}).DualSlots())
	assert.Empty(t, (&plugin.Plugin{Frontend: []plugin.FrontModule{{Slot: "home.section", Src: "ui/home.js"}}}).DualSlots())
}

// The admin's choice wins over the author's, which wins over the default.
func TestPlugin_EffectiveUIMode(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name             string
		preferred, admin plugin.UIMode
		want             plugin.UIMode
	}{
		{"nobody chose: native", "", "", plugin.UIModeNative},
		{"the author prefers the web module", plugin.UIModeWebview, "", plugin.UIModeWebview},
		{"the author prefers native", plugin.UIModeNative, "", plugin.UIModeNative},
		{"the admin overrides towards native", plugin.UIModeWebview, plugin.UIModeNative, plugin.UIModeNative},
		{"the admin overrides towards the web module", plugin.UIModeNative, plugin.UIModeWebview, plugin.UIModeWebview},
		{"the admin chooses where the author did not", "", plugin.UIModeWebview, plugin.UIModeWebview},
		{"the author leaves it to each device", plugin.UIModeAuto, "", plugin.UIModeAuto},
		{"the admin leaves it to each device", plugin.UIModeNative, plugin.UIModeAuto, plugin.UIModeAuto},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := dualPlugin()
			p.PreferredUI, p.UIMode = tc.preferred, tc.admin
			assert.Equal(t, tc.want, p.EffectiveUIMode())
		})
	}
}

// A dual slot is drawn one way and held the other; a slot declared once is
// drawn whatever the mode.
func TestPlugin_SplitByUIMode(t *testing.T) {
	t.Parallel()

	t.Run("native: the surface is drawn, the frame held", func(t *testing.T) {
		t.Parallel()
		p := dualPlugin()
		frontend, sdui, heldFrontend, heldSdui := p.SplitByUIMode()
		assert.Equal(t, []plugin.FrontModule{{Slot: "player.overlay", Src: "ui/overlay.js"}}, frontend)
		assert.Equal(t, []plugin.SduiSurface{{Slot: "library.sidebar"}, {Slot: "home.section"}}, sdui)
		assert.Equal(t, []plugin.FrontModule{{Slot: "home.section", Src: "ui/home.js"}}, heldFrontend)
		assert.Empty(t, heldSdui)
	})

	t.Run("webview: the frame is drawn, the surface held", func(t *testing.T) {
		t.Parallel()
		p := dualPlugin()
		p.UIMode = plugin.UIModeWebview
		frontend, sdui, heldFrontend, heldSdui := p.SplitByUIMode()
		assert.Equal(t, []plugin.FrontModule{{Slot: "home.section", Src: "ui/home.js"}, {Slot: "player.overlay", Src: "ui/overlay.js"}}, frontend)
		assert.Equal(t, []plugin.SduiSurface{{Slot: "library.sidebar"}}, sdui)
		assert.Empty(t, heldFrontend)
		assert.Equal(t, []plugin.SduiSurface{{Slot: "home.section"}}, heldSdui)
	})

	t.Run("auto: the frame is drawn, the surface held for a device that does not hold it", func(t *testing.T) {
		t.Parallel()
		p := dualPlugin()
		p.UIMode = plugin.UIModeAuto
		frontend, _, heldFrontend, heldSdui := p.SplitByUIMode()
		assert.Equal(t, []plugin.FrontModule{{Slot: "home.section", Src: "ui/home.js"}, {Slot: "player.overlay", Src: "ui/overlay.js"}}, frontend)
		assert.Empty(t, heldFrontend)
		assert.Equal(t, []plugin.SduiSurface{{Slot: "home.section"}}, heldSdui)
	})

	t.Run("no dual slot: the mode changes nothing", func(t *testing.T) {
		t.Parallel()
		p := &plugin.Plugin{Frontend: []plugin.FrontModule{{Slot: "player.overlay", Src: "ui/overlay.js"}}, Sdui: []plugin.SduiSurface{{Slot: "home.section"}}, UIMode: plugin.UIModeWebview}
		frontend, sdui, heldFrontend, heldSdui := p.SplitByUIMode()
		assert.Len(t, frontend, 1)
		assert.Len(t, sdui, 1)
		assert.Empty(t, heldFrontend)
		assert.Empty(t, heldSdui)
	})
}

func TestNewPluginFromManifest_CarriesThePreferredMode(t *testing.T) {
	t.Parallel()
	m := sduiManifest("home.section")
	m.WebRoot = "ui"
	m.Frontend = []plugin.FrontModule{{Slot: "home.section", Src: "ui/front.js"}}
	m.PreferredUI = plugin.UIModeWebview
	p, err := plugin.NewPluginFromManifest("id-1", "hash", &m)
	require.NoError(t, err)
	assert.Equal(t, plugin.UIModeWebview, p.PreferredUI)
	assert.Empty(t, p.UIMode, "a fresh install leaves the choice to the author")
	assert.Equal(t, plugin.UIModeWebview, p.EffectiveUIMode())
}
