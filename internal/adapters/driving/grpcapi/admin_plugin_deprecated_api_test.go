package grpcapi

import (
	"context"
	"testing"

	"github.com/eveyproject/evey/internal/adapters/driven/pluginrunner"
	"github.com/eveyproject/evey/internal/domain/plugin"
)

// usageResController is a resource controller that also carries the
// runner's deprecated API record.
type usageResController struct {
	fakePluginResourceController
	usage *plugin.APIUsage
}

func (u *usageResController) PluginDeprecatedFields(id string) []string { return u.usage.Fields(id) }

// The badge follows what the plugin sent, never a declared version: a plugin
// that sent no deprecated field has none.
func TestPluginProto_DeprecatedFieldsFromRuntimeUse(t *testing.T) {
	usage := plugin.NewAPIUsage()
	usage.MarkDeprecated("emits", plugin.FieldEmitEventPayload)
	usage.MarkDeprecated("both", plugin.FieldEventResponseResult)
	usage.MarkDeprecated("both", plugin.FieldEmitEventPayload)
	d := &adminPluginHandler{pluginRes: &usageResController{usage: usage}}
	for id, want := range map[string][]string{
		"emits": {"EmitEventRequest.payload -> payload_json"},
		"both": {
			"EmitEventRequest.payload -> payload_json",
			"EventResponse.result -> a typed result (metadata, history_users, history_export, request_fulfill) or result_json",
		},
		"clean": nil,
	} {
		pb := d.pluginProto(context.Background(), &plugin.Plugin{ID: id})
		if got := pb.GetDeprecatedFields(); len(got) != len(want) {
			t.Errorf("%s: fields %v, want %v", id, got, want)
		} else {
			for i := range got {
				if got[i] != want[i] {
					t.Errorf("%s: fields %v, want %v", id, got, want)
				}
			}
		}
		if pb.GetDeprecatedApi() != (len(want) > 0) {
			t.Errorf("%s: deprecated_api %v", id, pb.GetDeprecatedApi())
		}
	}
}

// The real runner satisfies the reader, and a nil one (plugins disabled)
// answers nothing instead of panicking.
func TestPluginProto_RunnerAndNilRunner(t *testing.T) {
	var _ pluginAPIUsageReader = (*pluginrunner.Runner)(nil)
	var nilRunner *pluginrunner.Runner
	d := &adminPluginHandler{pluginRes: nilRunner}
	if pb := d.pluginProto(context.Background(), &plugin.Plugin{ID: "x"}); pb.GetDeprecatedApi() || len(pb.GetDeprecatedFields()) != 0 {
		t.Errorf("nil runner: %+v", pb)
	}
	d = &adminPluginHandler{}
	if pb := d.pluginProto(context.Background(), &plugin.Plugin{ID: "x"}); pb.GetDeprecatedApi() {
		t.Error("no runner")
	}
}
