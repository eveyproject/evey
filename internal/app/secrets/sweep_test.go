package secrets

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	appconfig "github.com/eveyproject/evey/internal/app/config"
	"github.com/eveyproject/evey/internal/domain/plugin"
	pluginfakes "github.com/eveyproject/evey/internal/domain/plugin/fakes"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	"github.com/eveyproject/evey/internal/domain/webhook"
	webhookfakes "github.com/eveyproject/evey/internal/domain/webhook/fakes"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

// fakeLan holds the stored keys by "plugin/source"; every source is
// labelled "Living room".
type fakeLan map[string]string

func (f fakeLan) ListSecrets(context.Context) ([]plugin.LanStoredSecret, error) {
	var out []plugin.LanStoredSecret
	for _, k := range slices.Sorted(maps.Keys(f)) {
		pid, sid, _ := strings.Cut(k, "/")
		out = append(out, plugin.LanStoredSecret{PluginID: pid, SourceID: sid, Label: "Living room", Secret: f[k]})
	}
	return out, nil
}

func (f fakeLan) SetSecret(_ context.Context, pluginID, sourceID, secret string) error {
	f[pluginID+"/"+sourceID] = secret
	return nil
}

type world struct {
	config   *sharedfakes.FakeServerConfigRepository
	plugins  *pluginfakes.FakePluginRepository
	lan      fakeLan
	webhooks *webhookfakes.FakeRepository
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	w := &world{
		config:   sharedfakes.NewFakeServerConfigRepository(),
		plugins:  pluginfakes.NewFakePluginRepository(),
		lan:      fakeLan{"p1/src-1": "lan-secret"},
		webhooks: webhookfakes.NewFakeRepository(),
	}
	for k, v := range map[string]string{
		"api.tmdb_key":     "tmdb-plain",
		"smtp.password":    "smtp plain",
		"vapid.public_key": "public-stays",
		"server.name":      "stays",
		"api.omdb_key":     "",
	} {
		if err := w.config.Set(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.plugins.Create(ctx, &plugin.Plugin{
		ID: "p1", Name: "Importer",
		ConfigSchema: map[string]any{
			"token": map[string]any{"type": "password"},
			"url":   map[string]any{"type": "string"},
		},
		Config: map[string]any{"token": "plugin-token", "url": "http://source"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.webhooks.Create(ctx, &webhook.Config{
		ID: "w1", Name: "Hook", URL: "https://example.test", Events: []string{"*"},
		Secret: "whsec", Headers: map[string]string{"Authorization": "Bearer abc"},
	}); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) sweeper(box *Service) *Sweeper {
	return NewSweeper(box, w.config, w.plugins, w.lan, w.webhooks)
}

// stored reads back every secret slot of the world.
func (w *world) stored(t *testing.T) map[string]string {
	t.Helper()
	ctx := context.Background()
	out := map[string]string{}
	for _, k := range []string{"api.tmdb_key", "smtp.password", "vapid.public_key", "server.name", "api.omdb_key"} {
		get := w.config.Get
		if appconfig.IsSecretKey(k) {
			get = w.config.GetSealedSecret // the stored, sealed value
		}
		e, err := get(ctx, k)
		if err != nil {
			t.Fatal(err)
		}
		out["config:"+k] = e.Value
	}
	p, _ := w.plugins.GetByID(ctx, "p1")
	out["plugin:token"] = p.Config["token"].(string)
	out["plugin:url"] = p.Config["url"].(string)
	out["lan:p1"] = w.lan["p1/src-1"]
	h, _ := w.webhooks.GetByID(ctx, "w1")
	out["webhook:secret"] = h.Secret
	out["webhook:Authorization"] = h.Headers["Authorization"]
	return out
}

func boxWith(t *testing.T, keys ...secretbox.Key) *Service {
	t.Helper()
	ring, err := secretbox.NewKeyring(keys)
	if err != nil {
		t.Fatal(err)
	}
	return New(secretbox.LoadResult{Keyring: ring})
}

func newKey(t *testing.T) secretbox.Key {
	t.Helper()
	k, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

var aads = map[string]string{
	"config:api.tmdb_key":   secretbox.ServerConfigAAD("api.tmdb_key"),
	"config:smtp.password":  secretbox.ServerConfigAAD("smtp.password"),
	"plugin:token":          secretbox.PluginConfigAAD("p1", "token"),
	"lan:p1":                secretbox.PluginLanAAD("p1", "src-1"),
	"webhook:secret":        secretbox.WebhookSecretAAD("w1"),
	"webhook:Authorization": secretbox.WebhookHeaderAAD("w1", "Authorization"),
}

var plains = map[string]string{
	"config:api.tmdb_key":   "tmdb-plain",
	"config:smtp.password":  "smtp plain",
	"plugin:token":          "plugin-token",
	"lan:p1":                "lan-secret",
	"webhook:secret":        "whsec",
	"webhook:Authorization": "Bearer abc",
}

func TestSweepSealsPlaintextAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	box := boxWith(t, newKey(t))

	rep, err := w.sweeper(box).Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Sealed != len(plains) || rep.Resealed != 0 || len(rep.Unreadable) != 0 {
		t.Fatalf("first run %+v", rep)
	}
	first := w.stored(t)
	for slot, aad := range aads {
		v := first[slot]
		if !secretbox.IsSealed(v) || strings.Contains(v, plains[slot]) {
			t.Fatalf("%s not sealed: %q", slot, v)
		}
		if got, ok := box.Open(aad, v); !ok || got != plains[slot] {
			t.Fatalf("%s opens to %q, %v", slot, got, ok)
		}
	}
	// Not secrets, or empty: untouched.
	for slot, want := range map[string]string{"config:vapid.public_key": "public-stays", "config:server.name": "stays", "config:api.omdb_key": "", "plugin:url": "http://source"} {
		if first[slot] != want {
			t.Fatalf("%s = %q, want %q", slot, first[slot], want)
		}
	}

	rep, err = w.sweeper(box).Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Sealed != 0 || rep.Resealed != 0 || len(rep.Unreadable) != 0 {
		t.Fatalf("second run changed something: %+v", rep)
	}
	second := w.stored(t)
	for k := range first {
		if first[k] != second[k] {
			t.Fatalf("%s rewritten by the second run", k)
		}
	}
}

func TestSweepReSealsOldKeyToCurrent(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	old := newKey(t)
	if _, err := w.sweeper(boxWith(t, old)).Run(ctx); err != nil {
		t.Fatal(err)
	}
	cur := newKey(t)
	rotated := boxWith(t, cur, old)

	rep, err := w.sweeper(rotated).Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Resealed != len(plains) || rep.Sealed != 0 || len(rep.Unreadable) != 0 {
		t.Fatalf("rotation run %+v", rep)
	}
	for slot, aad := range aads {
		v := w.stored(t)[slot]
		if kid, _ := secretbox.KeyID(v); kid != cur.ID {
			t.Fatalf("%s still on key %s", slot, kid)
		}
		if got, ok := rotated.Open(aad, v); !ok || got != plains[slot] {
			t.Fatalf("%s opens to %q", slot, got)
		}
	}
	// The current key alone now opens everything: the old one can go.
	if un, _ := w.sweeper(boxWith(t, cur)).Unreadable(ctx); len(un) != 0 {
		t.Fatalf("unreadable after rotation: %+v", un)
	}
	if rep, _ := w.sweeper(rotated).Run(ctx); rep.Resealed != 0 || rep.Sealed != 0 {
		t.Fatalf("rotation not idempotent: %+v", rep)
	}
}

func TestSweepMalformedKeyFileRefusesWritesAndReports(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	good := boxWith(t, newKey(t))
	if _, err := w.sweeper(good).Run(ctx); err != nil {
		t.Fatal(err)
	}
	// A plaintext value written by a tool that bypassed the sealer.
	if err := w.config.Set(ctx, "api.tidb_key", "tidb-plain"); err != nil {
		t.Fatal(err)
	}
	before := w.stored(t)

	path := filepath.Join(t.TempDir(), "secrets.key")
	if err := os.WriteFile(path, []byte("not a key file"), 0o600); err != nil {
		t.Fatal(err)
	}
	box := Load(path)
	if box.KeyOK() || box.KeyError() == "" {
		t.Fatalf("key ok=%v err=%q", box.KeyOK(), box.KeyError())
	}
	if data, _ := os.ReadFile(path); string(data) != "not a key file" {
		t.Fatal("malformed key file overwritten")
	}

	sw := w.sweeper(box)
	sw.RunAtBoot(ctx) // must not panic nor write
	after := w.stored(t)
	for k := range before {
		if before[k] != after[k] {
			t.Fatalf("%s rewritten without a key", k)
		}
	}
	if e, _ := w.config.GetSealedSecret(ctx, "api.tidb_key"); e.Value != "tidb-plain" {
		t.Fatal("plaintext changed without a key")
	}
	st := sw.Status(ctx)
	if st.KeyOK || len(st.Unreadable) != len(plains) {
		t.Fatalf("status %+v", st)
	}

	// Every write of a secret is refused, never stored in clear.
	if _, err := box.Seal("x", "y"); !errors.Is(err, shared.ErrSecretKeyUnavailable) {
		t.Fatalf("seal err = %v", err)
	}
	seal := appconfig.SecretSealer(box)
	if _, err := seal("smtp.password", "new"); !errors.Is(err, shared.ErrSecretKeyUnavailable) {
		t.Fatalf("config sealer err = %v", err)
	}
	if v, err := seal("server.name", "plain ok"); err != nil || v != "plain ok" {
		t.Fatalf("non-secret write refused: %q %v", v, err)
	}
	// A value never encrypted still works; a sealed one reads as unset.
	legacy := sharedfakes.NewFakeServerConfigRepository()
	if err := legacy.Set(context.Background(), "api.tidb_key", "tidb-plain"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := appconfig.OpenSecret(context.Background(), legacy, box, "api.tidb_key"); err != nil || !ok || v != "tidb-plain" {
		t.Fatal("clear legacy value unreadable")
	}
	if v, ok := box.Open(aads["lan:p1"], after["lan:p1"]); ok || v != "" {
		t.Fatal("sealed value opened without a key")
	}
}

func TestSweepKeyLostReportsReentry(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	if _, err := w.sweeper(boxWith(t, newKey(t))).Run(ctx); err != nil {
		t.Fatal(err)
	}
	before := w.stored(t)

	// The key file is gone: a new one is created for new writes.
	box := Load(filepath.Join(t.TempDir(), "keys", "secrets.key"))
	if !box.KeyOK() || !box.KeyCreated() {
		t.Fatal("no key created")
	}
	sw := w.sweeper(box)
	rep, err := sw.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Sealed != 0 || rep.Resealed != 0 || len(rep.Unreadable) != len(plains) {
		t.Fatalf("run %+v", rep)
	}
	after := w.stored(t)
	for k := range before {
		if before[k] != after[k] {
			t.Fatalf("%s rewritten although it cannot be opened", k)
		}
	}
	got := map[string]bool{}
	for _, u := range sw.Status(ctx).Unreadable {
		got[u.Kind+"|"+u.Ref+"|"+u.Field+"|"+u.Label] = true
	}
	for _, want := range []string{
		"server_config|api.tmdb_key||", "server_config|smtp.password||",
		"plugin_config|p1|token|Importer", "plugin_lan|p1|src-1|Importer - Living room",
		"webhook|w1|secret|Hook", "webhook|w1|header:Authorization|Hook",
	} {
		if !got[want] {
			t.Fatalf("missing %s in %v", want, got)
		}
	}

	// Typed again: sealed with the new key, off the list.
	sealed, err := appconfig.SecretSealer(box)("api.tmdb_key", "new-tmdb")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.config.Set(ctx, "api.tmdb_key", sealed); err != nil {
		t.Fatal(err)
	}
	for _, u := range sw.Status(ctx).Unreadable {
		if u.Ref == "api.tmdb_key" {
			t.Fatal("re-entered secret still reported")
		}
	}
}

func TestSealedValueDoesNotOpenElsewhere(t *testing.T) {
	box := boxWith(t, newKey(t))
	sealed, err := box.Seal(secretbox.ServerConfigAAD("api.tmdb_key"), "tmdb")
	if err != nil {
		t.Fatal(err)
	}
	store := sharedfakes.NewFakeServerConfigRepository()
	ctx := context.Background()
	_ = store.Set(ctx, "api.tmdb_key", sealed)
	_ = store.Set(ctx, "api.omdb_key", sealed)
	if _, ok, _ := appconfig.OpenSecret(ctx, store, box, "api.omdb_key"); ok {
		t.Fatal("a value copied to another key opened")
	}
	if v, ok, err := appconfig.OpenSecret(ctx, store, box, "api.tmdb_key"); err != nil || !ok || v != "tmdb" {
		t.Fatal("value does not open in its own place")
	}
	// Seal leaves a sealed value (a caller writing back what it read) as is.
	again, _ := box.Seal(secretbox.ServerConfigAAD("api.tmdb_key"), sealed)
	if again != sealed {
		t.Fatal("sealed twice")
	}
}

// A LAN key is bound to its source: one source's sealed key copied onto
// another source of the same plugin is reported there, the original opens.
func TestSweepLanKeyBoundToItsSource(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	box := boxWith(t, newKey(t))
	if _, err := w.sweeper(box).Run(ctx); err != nil {
		t.Fatal(err)
	}
	w.lan["p1/src-2"] = w.lan["p1/src-1"]
	un, err := w.sweeper(box).Unreadable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var lan []string
	for _, u := range un {
		if u.Kind == KindPluginLan {
			lan = append(lan, u.Ref+"|"+u.Field)
		}
	}
	if !slices.Equal(lan, []string{"p1|src-2"}) {
		t.Fatalf("unreadable LAN keys %v", lan)
	}
}

// Only the declared secrets are swept: a setting named like a credential and
// not declared stays in clear and readable, and one an earlier version
// sealed by its name is reported at boot, left as it is.
func TestSweepSealsDeclaredSecretsOnlyAndReportsUndeclaredSealed(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	box := boxWith(t, newKey(t))
	oldSealed, err := box.Seal(secretbox.ServerConfigAAD("custom.webhook_token"), "was-sealed-by-name")
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"mediarequest.requester_ref_key": "plain-setting",
		"custom.webhook_token":           oldSealed,
	} {
		if serr := w.config.Set(ctx, k, v); serr != nil {
			t.Fatal(serr)
		}
	}

	rep, err := w.sweeper(box).Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := w.config.Get(ctx, "mediarequest.requester_ref_key")
	if e.Value != "plain-setting" {
		t.Fatalf("an undeclared *_key setting was changed: %q", e.Value)
	}
	if len(rep.SealedUndeclared) != 1 || rep.SealedUndeclared[0] != "custom.webhook_token" {
		t.Fatalf("undeclared sealed values reported %v", rep.SealedUndeclared)
	}
	if kept, _ := w.config.Get(ctx, "custom.webhook_token"); kept.Value != oldSealed {
		t.Fatal("an undeclared sealed value was rewritten")
	}
	// A declared secret is sealed and reads back.
	e, _ = w.config.GetSealedSecret(ctx, "api.tmdb_key")
	if got, ok := box.Open(secretbox.ServerConfigAAD("api.tmdb_key"), e.Value); !secretbox.IsSealed(e.Value) || !ok || got != "tmdb-plain" {
		t.Fatalf("declared secret %q -> %q %v", e.Value, got, ok)
	}
}
