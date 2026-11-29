package grpcapi

import (
	"context"
	"testing"

	"github.com/eveyproject/evey/internal/adapters/driven/pluginrunner"
	"github.com/eveyproject/evey/internal/domain/plugin"
)

// usageResController is a resource controller that also carries the
// runner's API usage record.
type usageResController struct {
	fakePluginResourceController
	usage *plugin.APIUsage
}

func (u *usageResController) PluginAPIUsage(id string) (string, bool) { return u.usage.Get(id) }

func TestPluginProto_ExposesAPIVersionAndDeprecation(t *testing.T) {
	usage := plugin.NewAPIUsage()
	usage.Declare("old", "1")
	usage.Declare("new", "2")
	usage.Declare("mixed", "2")
	usage.MarkDeprecated("mixed")
	d := &adminPluginHandler{pluginRes: &usageResController{usage: usage}}
	for id, want := range map[string]struct {
		version    string
		deprecated bool
	}{
		"old": {"1", true}, "new": {"2", false}, "mixed": {"2", true}, "never-started": {"", false},
	} {
		pb := d.pluginProto(context.Background(), &plugin.Plugin{ID: id})
		if pb.GetApiVersion() != want.version || pb.GetDeprecatedApi() != want.deprecated {
			t.Errorf("%s: api_version %q deprecated %v, want %+v", id, pb.GetApiVersion(), pb.GetDeprecatedApi(), want)
		}
	}
}

// The real runner satisfies the reader, and a nil one (plugins disabled)
// answers nothing instead of panicking.
func TestPluginProto_RunnerAndNilRunner(t *testing.T) {
	var _ pluginAPIUsageReader = (*pluginrunner.Runner)(nil)
	var nilRunner *pluginrunner.Runner
	d := &adminPluginHandler{pluginRes: nilRunner}
	if pb := d.pluginProto(context.Background(), &plugin.Plugin{ID: "x"}); pb.GetApiVersion() != "" || pb.GetDeprecatedApi() {
		t.Errorf("nil runner: %+v", pb)
	}
	d = &adminPluginHandler{}
	if pb := d.pluginProto(context.Background(), &plugin.Plugin{ID: "x"}); pb.GetDeprecatedApi() {
		t.Error("no runner")
	}
}
