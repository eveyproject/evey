package pluginhost

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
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
	assert.Empty(t, usage.Fields("plg-1"), "payload_json alone is the current API")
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

// A Struct payload still works, marks the plugin deprecated, logs a WARN
// naming the plugin, the field and its replacement, and one for a value with
// no kind, with its path.
func TestHostEmitEvent_StructFallbackWarnsAndMarksDeprecated(t *testing.T) {
	logs := captureSlog(t)
	usage := plugindomain.NewAPIUsage()
	h := newTestHostServer().WithAPIUsage(usage)
	bus := h.events.(*fakeEventBus)

	payload, err := structpb.NewStruct(map[string]any{"key": "value"})
	require.NoError(t, err)
	payload.Fields["broken"] = &structpb.Value{}

	_, err = h.EmitEvent(ctxWithPluginID("plg-1"), &pluginv1.EmitEventRequest{EventType: "e", Payload: payload}) //nolint:staticcheck // the deprecated payload under test
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"key": "value", "broken": nil}, bus.published[0].(pluginEmittedEvent).payload)
	assert.Equal(t, []string{plugindomain.FieldEmitEventPayload}, usage.Fields("plg-1"))
	out := logs.String()
	assert.Contains(t, out, `level=WARN msg="plugin uses a deprecated plugin API field" plugin=plg-1 field=EmitEventRequest.payload use_instead=payload_json`)
	assert.Contains(t, out, `msg="plugin sent a Struct value with no kind set, read as null" plugin=plg-1 field=EmitEventRequest.payload paths=[broken]`)
}

// payload_json alone: no WARN at all.
func TestHostEmitEvent_PayloadJSONNoWarn(t *testing.T) {
	logs := captureSlog(t)
	usage := plugindomain.NewAPIUsage()
	h := newTestHostServer().WithAPIUsage(usage)
	_, err := h.EmitEvent(ctxWithPluginID("plg-1"), &pluginv1.EmitEventRequest{EventType: "e", PayloadJson: `{"a":1}`})
	require.NoError(t, err)
	assert.NotContains(t, logs.String(), "level=WARN")
	assert.Empty(t, usage.Fields("plg-1"))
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
	assert.Equal(t, []string{plugindomain.FieldEmitEventPayload}, usage.Fields("plg-1"))
}
