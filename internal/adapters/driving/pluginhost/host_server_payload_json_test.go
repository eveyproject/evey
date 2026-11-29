package pluginhost

import (
	"bytes"
	"log/slog"
	"math"
	"strings"
	"testing"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/domain/library"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

// captureSlog routes the default logger to a buffer for the test.
func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestHostEmitEvent_PayloadJSON(t *testing.T) {
	usage := plugindomain.NewAPIUsage()
	usage.Declare("plg-1", "2")
	h := newTestHostServer().WithAPIUsage(usage)
	bus := h.events.(*fakeEventBus)

	_, err := h.EmitEvent(ctxWithPluginID("plg-1"), &pluginv1.EmitEventRequest{
		EventType:   "custom.event",
		PayloadJson: ` {"key": "value", "n": 3, "nested": {"ok": true}} `,
	})
	require.NoError(t, err)
	require.Len(t, bus.published, 1)
	evt := bus.published[0].(pluginEmittedEvent)
	assert.Equal(t, map[string]any{"key": "value", "n": float64(3), "nested": map[string]any{"ok": true}}, evt.payload)
	_, deprecated := usage.Get("plg-1")
	assert.False(t, deprecated, "payload_json alone is the current API")
}

func TestHostEmitEvent_NoPayloadIsEmptyObject(t *testing.T) {
	h := newTestHostServer()
	bus := h.events.(*fakeEventBus)
	_, err := h.EmitEvent(ctxWithPluginID("plg-1"), &pluginv1.EmitEventRequest{EventType: "e", PayloadJson: "  "})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{}, bus.published[0].(pluginEmittedEvent).payload)
}

func TestHostEmitEvent_RefusesPayloadJSONThatIsNotAnObject(t *testing.T) {
	for name, js := range map[string]string{
		"array":     `[1, 2]`,
		"string":    `"text"`,
		"malformed": `{"key": `,
		"trailing":  `{} {}`,
		"too big":   `{"k": "` + strings.Repeat("a", 1<<20) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := newTestHostServer()
			bus := h.events.(*fakeEventBus)
			_, err := h.EmitEvent(ctxWithPluginID("plg-1"), &pluginv1.EmitEventRequest{EventType: "e", PayloadJson: js})
			require.Error(t, err)
			assert.Equal(t, codes.InvalidArgument, status.Code(err))
			assert.Contains(t, status.Convert(err).Message(), "payload_json")
			assert.Empty(t, bus.published)
		})
	}
}

// A Struct payload still works, marks the plugin deprecated, and a value with
// no kind is logged with its path.
func TestHostEmitEvent_StructFallbackWarnsAndMarksDeprecated(t *testing.T) {
	logs := captureSlog(t)
	usage := plugindomain.NewAPIUsage()
	usage.Declare("plg-1", "2")
	h := newTestHostServer().WithAPIUsage(usage)
	bus := h.events.(*fakeEventBus)

	payload, err := structpb.NewStruct(map[string]any{"key": "value"})
	require.NoError(t, err)
	payload.Fields["broken"] = &structpb.Value{}

	_, err = h.EmitEvent(ctxWithPluginID("plg-1"), &pluginv1.EmitEventRequest{EventType: "e", Payload: payload}) //nolint:staticcheck // the deprecated payload under test
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"key": "value", "broken": nil}, bus.published[0].(pluginEmittedEvent).payload)
	_, deprecated := usage.Get("plg-1")
	assert.True(t, deprecated)
	out := logs.String()
	assert.Contains(t, out, "level=WARN")
	assert.Contains(t, out, "plugin=plg-1")
	assert.Contains(t, out, "broken")
}

// payload_json wins over a Struct sent next to it, which still counts as
// deprecated use.
func TestHostEmitEvent_PayloadJSONWinsOverStruct(t *testing.T) {
	usage := plugindomain.NewAPIUsage()
	h := newTestHostServer().WithAPIUsage(usage)
	bus := h.events.(*fakeEventBus)
	payload, err := structpb.NewStruct(map[string]any{"from": "struct"})
	require.NoError(t, err)
	_, err = h.EmitEvent(ctxWithPluginID("plg-1"), &pluginv1.EmitEventRequest{EventType: "e", Payload: payload, PayloadJson: `{"from":"json"}`}) //nolint:staticcheck // the deprecated payload under test
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"from": "json"}, bus.published[0].(pluginEmittedEvent).payload)
	_, deprecated := usage.Get("plg-1")
	assert.True(t, deprecated)
}

func TestMediaStreamToProto_BitrateBpsClamped(t *testing.T) {
	ptr := func(v int64) *int64 { return &v }
	for _, tc := range []struct {
		in   *int64
		want int32
	}{
		{nil, 0},
		{ptr(8_000_000), 8_000_000},
		{ptr(math.MaxInt32 + 1), math.MaxInt32},
		{ptr(-5), -5},
	} {
		pb := mediaStreamToProto(&library.MediaStream{StreamType: library.StreamTypeVideo, Codec: "hevc", Bitrate: tc.in})
		assert.Equal(t, tc.want, pb.GetBitrateBps())
		if tc.in != nil {
			assert.Equal(t, *tc.in, pb.GetBitrate()) //nolint:staticcheck // the deprecated field stays filled
		}
	}
	w, h := 3840, 2160
	pb := mediaStreamToProto(&library.MediaStream{StreamIndex: 2, Width: &w, Height: &h})
	assert.Equal(t, int32(2), pb.GetIndex())
	assert.Equal(t, int32(3840), pb.GetWidth())
	assert.Equal(t, int32(2160), pb.GetHeight())
	assert.Nil(t, mediaStreamToProto(nil))
}
