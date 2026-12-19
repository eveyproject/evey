package plugin_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/sdui"
)

// sduiAssetTree lays the fixtures of testdata/sdui out as an installed
// plugin: <dir>/plg-1/assets/<name>, plus what a test adds.
func sduiAssetTree(t *testing.T, extra map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "plg-1", "assets")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "sky"), 0o755))
	entries, err := os.ReadDir(filepath.Join("testdata", "sdui"))
	require.NoError(t, err)
	for _, e := range entries {
		data, readErr := os.ReadFile(filepath.Join("testdata", "sdui", e.Name()))
		require.NoError(t, readErr)
		require.NoError(t, os.WriteFile(filepath.Join(root, e.Name()), data, 0o644))
	}
	for name, data := range extra {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), data, 0o644))
	}
	return dir
}

func TestSduiAssetDir_Video(t *testing.T) {
	h264, err := os.ReadFile(filepath.Join("testdata", "sdui", "h264.mp4"))
	require.NoError(t, err)
	// The same H.264 file, padded past the limit by a trailing "free" box.
	heavy := append(append([]byte{}, h264...), make([]byte, sdui.MaxVideoBytes)...)
	dir := sduiAssetTree(t, map[string][]byte{
		"heavy.mp4":     heavy,
		"sky/clear.mp4": h264,
		"text.mp4":      []byte("not a video at all, only named like one"),
		"renamed.mp4":   mustRead(t, "px.png"),
	})
	assets := appplugin.NewSduiAssetDir(dir)

	for path, want := range map[string]bool{
		"h264.mp4":       true,
		"sky/clear.mp4":  true,
		"h264-audio.mp4": true,  // the clients play the loop muted
		"hevc.mp4":       false, // not every client decodes it
		"audio-only.mp4": false, // nothing to draw
		"heavy.mp4":      false, // over MaxVideoBytes
		"text.mp4":       false,
		"renamed.mp4":    false,
		"missing.mp4":    false,
	} {
		assert.Equal(t, want, assets.Check("plg-1", "assets", sdui.AssetVideo, path), path)
	}
}

func TestSduiAssetDir_Image(t *testing.T) {
	png := mustRead(t, "px.png")
	dir := sduiAssetTree(t, map[string][]byte{
		"heavy.png": append(append([]byte{}, png...), make([]byte, sdui.MaxImageBytes)...),
		"page.png":  []byte("<html><body>not a picture</body></html>"),
	})
	assets := appplugin.NewSduiAssetDir(dir)

	for path, want := range map[string]bool{
		"px.png":      true,
		"px.jpg":      true,
		"px.webp":     true,
		"heavy.png":   false, // over MaxImageBytes
		"page.png":    false,
		"h264.mp4":    false, // a video is not an image
		"missing.png": false,
	} {
		assert.Equal(t, want, assets.Check("plg-1", "assets", sdui.AssetImage, path), path)
	}
}

// The check never leaves the plugin's own directory: not through the plugin
// id, the web_root, or a link the plugin planted.
func TestSduiAssetDir_StaysInsideThePlugin(t *testing.T) {
	dir := sduiAssetTree(t, nil)
	outside := filepath.Join(dir, "secret.png")
	require.NoError(t, os.WriteFile(outside, mustRead(t, "px.png"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "plg-1", "assets", "link.png")))
	assets := appplugin.NewSduiAssetDir(dir)

	assert.True(t, assets.Check("plg-1", "assets", sdui.AssetImage, "px.png"))
	assert.False(t, assets.Check("plg-1", "assets", sdui.AssetImage, "link.png"))
	assert.False(t, assets.Check("plg-1", "..", sdui.AssetImage, "secret.png"))
	assert.False(t, assets.Check("plg-1", "/"+dir, sdui.AssetImage, "secret.png"))
	assert.False(t, assets.Check("..", "", sdui.AssetImage, "secret.png"))
	assert.False(t, assets.Check("plg-1/..", "", sdui.AssetImage, "secret.png"))
	assert.False(t, assets.Check("", "assets", sdui.AssetImage, "px.png"))
}

func mustRead(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "sdui", name))
	require.NoError(t, err)
	return data
}

// The service measures the files a document names before it sends it: a
// picture that is refused gives way to its fallback, and the one that
// passes is left as the plugin wrote it.
func TestSduiService_ChecksThePicturesOfADocument(t *testing.T) {
	dir := sduiAssetTree(t, nil)
	p := sduiPlugin("plg-1")
	p.WebRoot = "assets"
	svc, _ := sduiFixture(t, p, plugindomain.Answer{Handled: true, JSON: map[string]any{"nodes": []any{
		map[string]any{"type": "video", "src": "hevc.mp4", "fallback": map[string]any{"type": "image", "src": "px.jpg"}},
		map[string]any{"type": "video", "src": "h264.mp4", "poster": "missing.jpg"},
		map[string]any{"type": "image", "src": "missing.png", "fallback": map[string]any{"type": "text", "value": "no picture"}},
		map[string]any{"type": "image", "src": "missing.png"},
	}}}, nil)
	svc.WithAssets(appplugin.NewSduiAssetDir(dir))

	doc, err := svc.Render(t.Context(), appplugin.SduiRequest{PluginID: "plg-1", Slot: "media.detail.sidebar", Surface: "web"})
	require.NoError(t, err)
	raw, err := json.Marshal(doc.Nodes)
	require.NoError(t, err)
	assert.JSONEq(t, `[
		{"type":"image","src":"px.jpg","alt":"","fit":"contain","size":"auto","rev":""},
		{"type":"video","src":"h264.mp4","poster":"","alt":"","rev":""},
		{"type":"text","value":"no picture","tone":"default","size":"md","weight":"regular"}
	]`, string(raw))
}

// A plugin that declares no web_root serves no file: every picture is
// refused, whatever lies on disk.
func TestSduiService_NoWebRootNoPicture(t *testing.T) {
	dir := sduiAssetTree(t, nil)
	svc, _ := sduiFixture(t, sduiPlugin("plg-1"), plugindomain.Answer{Handled: true, JSON: map[string]any{"nodes": []any{
		map[string]any{"type": "image", "src": "assets/px.png"},
	}}}, nil)
	svc.WithAssets(appplugin.NewSduiAssetDir(dir))

	doc, err := svc.Render(t.Context(), appplugin.SduiRequest{PluginID: "plg-1", Slot: "media.detail.sidebar", Surface: "web"})
	require.NoError(t, err)
	assert.Empty(t, doc.Nodes)
}
