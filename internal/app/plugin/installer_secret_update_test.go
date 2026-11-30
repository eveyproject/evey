package plugin_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	plugindomain "github.com/eveyproject/evey/internal/domain/plugin"
	plgfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

func updateTestBox(t *testing.T) *appsecrets.Service {
	t.Helper()
	k, err := secretbox.GenerateKey()
	require.NoError(t, err)
	ring, err := secretbox.NewKeyring([]secretbox.Key{k})
	require.NoError(t, err)
	return appsecrets.New(secretbox.LoadResult{Keyring: ring})
}

type secretUpdateRig struct {
	svc    *appplugin.InstallerService
	repo   *plgfakes.FakePluginRepository
	parser *plgfakes.FakeManifestParser
	fs     *plgfakes.FakePluginFileSystem
	box    *appsecrets.Service
	id     string
	// prevSealed is the stored value of a field secret in both versions.
	prevSealed string
	// legacySealed is the stored value of a field the update un-marks secret.
	legacySealed string
}

// newSecretUpdateRig installs v1, where "token" is a plain string, and stores
// a config holding it in clear next to values already sealed.
func newSecretUpdateRig(t *testing.T, installBox shared.SecretBox) *secretUpdateRig {
	t.Helper()
	r := &secretUpdateRig{
		repo:   plgfakes.NewFakePluginRepository(),
		parser: plgfakes.NewFakeManifestParser(),
		fs:     plgfakes.NewFakePluginFileSystem(),
		box:    updateTestBox(t),
	}
	if installBox == nil {
		installBox = r.box
	}
	r.svc = appplugin.NewInstallerService(r.repo, plgfakes.NewFakePluginRunner(), r.parser, sharedfakes.NewFakeEventBus(),
		appplugin.InstallerWithInstaller(plgfakes.NewFakePluginInstaller()),
		appplugin.InstallerWithAnalyzer(plgfakes.NewFakePluginAnalyzer()),
		appplugin.InstallerWithPluginDir("/tmp/test-plugins"),
		appplugin.InstallerWithFileSystem(r.fs),
		appplugin.InstallerWithSecretBox(installBox),
	)
	v1 := goManifestVersioned("secret-update", "1.0.0")
	v1.ConfigSchema = map[string]any{
		"token":  map[string]any{"type": "string"},
		"kept":   map[string]any{"type": "password"},
		"legacy": map[string]any{"type": "string", "secret": true},
		"note":   map[string]any{"type": "string"},
	}
	r.parser.Result = v1
	p, err := r.svc.InstallPlugin(context.Background(), tmpZip(t, "v1"))
	require.NoError(t, err)
	r.id = p.ID

	r.prevSealed, err = r.box.Seal(secretbox.PluginConfigAAD(r.id, "kept"), "kept-1")
	require.NoError(t, err)
	r.legacySealed, err = r.box.Seal(secretbox.PluginConfigAAD(r.id, "legacy"), "legacy-1")
	require.NoError(t, err)
	require.NoError(t, r.repo.UpdateConfig(context.Background(), r.id, map[string]any{
		"token": "tok-1", "kept": r.prevSealed, "legacy": r.legacySealed, "note": "hello",
	}))

	v2 := goManifestVersioned("secret-update", "2.0.0")
	v2.ConfigSchema = map[string]any{
		"token":  map[string]any{"type": "password"},
		"kept":   map[string]any{"type": "password"},
		"legacy": map[string]any{"type": "string"},
		"note":   map[string]any{"type": "string"},
	}
	r.parser.Result = v2
	return r
}

func (r *secretUpdateRig) stored(t *testing.T) *plugindomain.Plugin {
	t.Helper()
	p, err := r.repo.GetByID(context.Background(), r.id)
	require.NoError(t, err)
	return p
}

func (r *secretUpdateRig) assertSealedAfterUpdate(t *testing.T) {
	t.Helper()
	p := r.stored(t)
	assert.Equal(t, "2.0.0", p.Version)
	token, _ := p.Config["token"].(string)
	assert.True(t, secretbox.IsSealed(token), "the field made secret is stored sealed right after the update")
	assert.NotContains(t, token, "tok-1")
	assert.Equal(t, r.prevSealed, p.Config["kept"], "an already sealed value is kept byte for byte")
	assert.Equal(t, r.legacySealed, p.Config["legacy"], "a field no longer secret keeps its sealed value")
	assert.Equal(t, "hello", p.Config["note"])

	for key, want := range map[string]string{"token": "tok-1", "kept": "kept-1", "legacy": "legacy-1", "note": "hello"} {
		plain, ok := plugindomain.OpenConfigValue(r.box, r.id, key, p.Config[key])
		assert.True(t, ok, key)
		assert.Equal(t, want, plain, key)
	}
	q := appplugin.NewQueryService(r.repo, nil).WithSecretBox(r.box)
	res, err := q.GetPluginConfig(context.Background(), r.id)
	require.NoError(t, err)
	assert.Empty(t, res.NeedsReentry)
}

// An update that marks a clear field secret seals it with the row write, no
// boot sweep needed.
func TestUpdate_SealsFieldMadeSecret_Install(t *testing.T) {
	r := newSecretUpdateRig(t, nil)
	_, err := r.svc.InstallPlugin(context.Background(), tmpZip(t, "v2"))
	require.NoError(t, err)
	r.assertSealedAfterUpdate(t)

	// A second update with the same schema changes no stored value.
	before := maps.Clone(r.stored(t).Config)
	r.parser.Result.Version = "2.0.1"
	_, err = r.svc.InstallPlugin(context.Background(), tmpZip(t, "v2.0.1"))
	require.NoError(t, err)
	assert.Equal(t, before, r.stored(t).Config, "sealed values are never sealed again")
}

// The previewed update path goes through the same step.
func TestUpdate_SealsFieldMadeSecret_ApplyUpdate(t *testing.T) {
	r := newSecretUpdateRig(t, nil)
	zip := tmpZip(t, "v2")
	raw, err := os.ReadFile(zip)
	require.NoError(t, err)
	sum := sha256.Sum256(raw)
	_, err = r.svc.ApplyUpdate(context.Background(), r.id, zip, hex.EncodeToString(sum[:]), false)
	require.NoError(t, err)
	r.assertSealedAfterUpdate(t)
}

// Without a master key the update is refused before any file or row moves:
// a value now secret is never stored in clear under its new schema.
func TestUpdate_KeyUnavailable_RefusedRowUntouched(t *testing.T) {
	noKey := appsecrets.New(secretbox.LoadResult{Err: secretbox.ErrMalformedKeyFile})
	r := newSecretUpdateRig(t, noKey)
	before := r.stored(t)
	beforeCfg := maps.Clone(before.Config)

	_, err := r.svc.InstallPlugin(context.Background(), tmpZip(t, "v2"))
	require.Error(t, err)
	require.ErrorIs(t, err, shared.ErrSecretKeyUnavailable)

	after := r.stored(t)
	assert.Equal(t, "1.0.0", after.Version)
	assert.Equal(t, beforeCfg, after.Config)
	assert.Equal(t, before.ConfigSchema, after.ConfigSchema)
	assert.Empty(t, r.fs.Renamed, "the live version was never moved")
}

// Without a key, an update with no clear value to seal still goes through.
func TestUpdate_KeyUnavailable_NothingToSeal_Proceeds(t *testing.T) {
	noKey := appsecrets.New(secretbox.LoadResult{Err: secretbox.ErrMalformedKeyFile})
	r := newSecretUpdateRig(t, noKey)
	r.parser.Result.ConfigSchema["token"] = map[string]any{"type": "string"}

	_, err := r.svc.InstallPlugin(context.Background(), tmpZip(t, "v2"))
	require.NoError(t, err)
	p := r.stored(t)
	assert.Equal(t, "2.0.0", p.Version)
	assert.Equal(t, "tok-1", p.Config["token"])
	assert.Equal(t, r.prevSealed, p.Config["kept"])
}

// An automatic update from the followed repository seals the same way, and
// without a key it is not applied.
func TestUpdate_SealsFieldMadeSecret_AutoUpdate(t *testing.T) {
	for _, keyOK := range []bool{true, false} {
		box := updateTestBox(t)
		var installBox shared.SecretBox = box
		if !keyOK {
			installBox = appsecrets.New(secretbox.LoadResult{Err: secretbox.ErrMalformedKeyFile})
		}
		rig := newAutoRig(t, "warn", appplugin.InstallerWithSecretBox(installBox))
		p := rig.installFromRepo(t, &rig.key)
		require.NoError(t, rig.plugins.UpdateConfig(context.Background(), p.ID, map[string]any{"token": "tok-1"}))

		next := goManifestVersioned("thing", "1.0.1")
		next.ConfigSchema = map[string]any{"token": map[string]any{"type": "password"}}
		rig.publish(t, next, rig.signed(t, "v101"))
		st, _ := rig.upd.Check(context.Background(), p.ID)

		stored := rig.stored(t, p.ID)
		token, _ := stored.Config["token"].(string)
		if !keyOK {
			assert.NotEqual(t, plugindomain.UpdateApplied, st.Outcome)
			assert.Equal(t, "1.0.0", stored.Version)
			assert.Equal(t, "tok-1", token)
			continue
		}
		assert.Equal(t, plugindomain.UpdateApplied, st.Outcome, st.Reason)
		assert.Equal(t, "1.0.1", stored.Version)
		require.True(t, secretbox.IsSealed(token))
		plain, ok := plugindomain.OpenConfigValue(box, p.ID, "token", token)
		assert.True(t, ok)
		assert.Equal(t, "tok-1", plain)
	}
}
