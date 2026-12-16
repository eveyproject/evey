package plugin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	plgfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
)

func uiModeRig(t *testing.T, stored *plugindomain.Plugin) (*appplugin.InstallerService, *plgfakes.FakePluginRepository) {
	t.Helper()
	repo := plgfakes.NewFakePluginRepository()
	require.NoError(t, repo.Create(context.Background(), stored))
	return appplugin.NewInstallerService(repo, plgfakes.NewFakePluginRunner(), plgfakes.NewFakeManifestParser(), sharedfakes.NewFakeEventBus()), repo
}

func dualStored() *plugindomain.Plugin {
	return &plugindomain.Plugin{
		ID: "dual-1", Name: "dual", Kind: plugindomain.KindPlugin, Version: "1.0.0", WebRoot: "ui",
		Frontend:    []plugindomain.FrontModule{{Slot: "home.section", Src: "ui/home.js"}},
		Sdui:        []plugindomain.SduiSurface{{Slot: "home.section"}},
		PreferredUI: plugindomain.UIModeWebview,
	}
}

// The admin's choice is stored, wins over the author's, and can be handed
// back to the author.
func TestInstaller_SetUIMode(t *testing.T) {
	t.Parallel()
	svc, _ := uiModeRig(t, dualStored())
	ctx := context.Background()

	p, err := svc.SetUIMode(ctx, "dual-1", plugindomain.UIModeNative)
	require.NoError(t, err)
	assert.Equal(t, plugindomain.UIModeNative, p.UIMode)
	assert.Equal(t, plugindomain.UIModeNative, p.EffectiveUIMode())
	assert.Equal(t, plugindomain.UIModeWebview, p.PreferredUI, "the author's preference is not rewritten")

	p, err = svc.SetUIMode(ctx, "dual-1", "")
	require.NoError(t, err)
	assert.Empty(t, p.UIMode)
	assert.Equal(t, plugindomain.UIModeWebview, p.EffectiveUIMode(), "back to the author's choice")
}

func TestInstaller_SetUIMode_Refusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("an unknown mode", func(t *testing.T) {
		t.Parallel()
		svc, repo := uiModeRig(t, dualStored())
		_, err := svc.SetUIMode(ctx, "dual-1", "iframe")
		require.ErrorIs(t, err, appplugin.ErrInvalidUIMode)
		stored, getErr := repo.GetByID(ctx, "dual-1")
		require.NoError(t, getErr)
		assert.Empty(t, stored.UIMode)
	})

	t.Run("an unknown plugin", func(t *testing.T) {
		t.Parallel()
		svc, _ := uiModeRig(t, dualStored())
		_, err := svc.SetUIMode(ctx, "nope", plugindomain.UIModeNative)
		require.ErrorIs(t, err, appplugin.ErrPluginNotFound)
	})

	t.Run("a plugin with no slot declared both ways has nothing to choose", func(t *testing.T) {
		t.Parallel()
		single := dualStored()
		single.Frontend = nil
		svc, _ := uiModeRig(t, single)
		_, err := svc.SetUIMode(ctx, "dual-1", plugindomain.UIModeWebview)
		require.ErrorIs(t, err, appplugin.ErrNoDualSlot)
		// Clearing a choice is always allowed: an update may have dropped
		// the dual slot after the admin chose.
		_, err = svc.SetUIMode(ctx, "dual-1", "")
		require.NoError(t, err)
	})
}
