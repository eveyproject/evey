package pluginrunner

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/plugin"
)

// The sdui list of plugin.yaml reaches the manifest as written, and passes
// the domain validation an install runs next.
func TestParse_SduiSurfaces(t *testing.T) {
	yml := `
name: native-widget
kind: plugin
version: "1.0.0"
language: nodejs
entrypoint: node main.js
permissions:
  - api.library
sdui:
  - slot: home.section
  - slot: media.detail.sidebar
`
	m, err := NewManifestParser().Parse(createTestZip(t, "plugin.yaml", yml))
	require.NoError(t, err)
	assert.Equal(t, []plugin.SduiSurface{{Slot: "home.section"}, {Slot: "media.detail.sidebar"}}, m.Sdui)
	assert.Empty(t, m.Frontend)
	require.NoError(t, m.Validate())
}
