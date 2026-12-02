package secrets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sort"
	"strings"

	appconfig "github.com/eveyproject/evey/internal/app/config"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/webhook"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

// Kinds of stored secret, as SystemInfo.secrets reports them.
const (
	KindServerConfig = "server_config"
	KindPluginConfig = "plugin_config"
	KindPluginLan    = "plugin_lan"
	KindWebhook      = "webhook"
)

// Unreadable is one stored secret the server cannot decrypt.
type Unreadable struct {
	Kind string
	Ref  string // config key, plugin id or webhook id
	// Field is the plugin config field, the LAN source id, or "secret" or
	// "header:<name>" of a webhook.
	Field string
	Label string // plugin or webhook name; for a LAN source "<plugin> - <source label>"
}

// SweepReport is what one pass did.
type SweepReport struct {
	Sealed     int
	Resealed   int
	Unreadable []Unreadable
	// SealedUndeclared lists the server_config keys that hold a sealed value
	// but are not declared secrets (appconfig.RegisterSecretKey): sealed by
	// the rule on names an earlier version used. Their readers get the
	// sealed text; they are left as they are and reported.
	SealedUndeclared []string
}

// The stores the sweep reads and rewrites. Each write touches the secret
// column alone, so a sweep never replays a stale snapshot of anything else.
type (
	ConfigStore interface {
		List(ctx context.Context) ([]*shared.ServerConfigEntry, error)
		Set(ctx context.Context, key, value string) error
		shared.ServerConfigSecretReader
	}
	PluginStore interface {
		List(ctx context.Context) ([]*plugin.Plugin, error)
		UpdateConfig(ctx context.Context, id string, config map[string]any) error
	}
	LanStore interface {
		ListSecrets(ctx context.Context) ([]plugin.LanStoredSecret, error)
		SetSecret(ctx context.Context, pluginID, sourceID, secret string) error
	}
	WebhookStore interface {
		List(ctx context.Context) ([]*webhook.Config, error)
		Update(ctx context.Context, cfg *webhook.Config) error
	}
)

// Sweeper finds every stored secret. Run seals the clear ones and re-seals
// those sealed with an older key; Unreadable only reports.
type Sweeper struct {
	box      *Service
	config   ConfigStore
	plugins  PluginStore
	lan      LanStore
	webhooks WebhookStore
}

// NewSweeper takes the raw stores; any of them may be nil.
func NewSweeper(box *Service, config ConfigStore, plugins PluginStore, lan LanStore, webhooks WebhookStore) *Sweeper {
	return &Sweeper{box: box, config: config, plugins: plugins, lan: lan, webhooks: webhooks}
}

// slot is one stored secret: where it lives, its value, how to rewrite it.
type slot struct {
	where Unreadable
	aad   string
	value string
}

// decide returns the value to store instead, or ok=false to leave it.
func (w *Sweeper) decide(s slot, rep *SweepReport) (string, bool, error) {
	if s.value == "" {
		return "", false, nil
	}
	if !secretbox.IsSealed(s.value) {
		if !w.box.KeyOK() {
			return "", false, nil
		}
		sealed, err := w.box.Seal(s.aad, s.value)
		if err != nil {
			return "", false, err
		}
		rep.Sealed++
		return sealed, true, nil
	}
	plain, ok := w.box.Open(s.aad, s.value)
	if !ok {
		rep.Unreadable = append(rep.Unreadable, s.where)
		return "", false, nil
	}
	if !w.box.needsReseal(s.value) {
		return "", false, nil
	}
	// Seal ignores a value that looks sealed; plain never does here.
	sealed, err := w.box.ring.Seal(s.aad, plain)
	if err != nil {
		return "", false, err
	}
	rep.Resealed++
	return sealed, true, nil
}

// Run encrypts every clear secret and re-seals values of older keys. A value
// it cannot open is left untouched and reported. Running it again changes
// nothing.
func (w *Sweeper) Run(ctx context.Context) (SweepReport, error) {
	return w.pass(ctx, true)
}

// Unreadable lists the stored secrets the server cannot decrypt, writing nothing.
func (w *Sweeper) Unreadable(ctx context.Context) ([]Unreadable, error) {
	rep, err := w.pass(ctx, false)
	return rep.Unreadable, err
}

func (w *Sweeper) pass(ctx context.Context, write bool) (SweepReport, error) {
	var rep SweepReport
	var errs []string
	note := func(err error) {
		if err != nil {
			errs = append(errs, err.Error())
		}
	}
	note(w.sweepConfig(ctx, write, &rep))
	note(w.sweepPlugins(ctx, write, &rep))
	note(w.sweepLan(ctx, write, &rep))
	note(w.sweepWebhooks(ctx, write, &rep))
	sort.SliceStable(rep.Unreadable, func(i, j int) bool {
		a, b := rep.Unreadable[i], rep.Unreadable[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Ref != b.Ref {
			return a.Ref < b.Ref
		}
		return a.Field < b.Field
	})
	if len(errs) > 0 {
		return rep, fmt.Errorf("secrets sweep: %s", strings.Join(errs, "; "))
	}
	return rep, nil
}

func (w *Sweeper) sweepConfig(ctx context.Context, write bool, rep *SweepReport) error {
	if w.config == nil {
		return nil
	}
	entries, err := w.config.List(ctx)
	if err != nil {
		return fmt.Errorf("server config: %w", err)
	}
	// A listing masks the declared secrets: it serves to find a sealed
	// value under a key that is not declared. The secrets themselves are
	// read sealed, one by one.
	for _, e := range entries {
		if e != nil && !appconfig.IsSecretKey(e.Key) && secretbox.IsSealed(e.Value) {
			rep.SealedUndeclared = append(rep.SealedUndeclared, e.Key)
		}
	}
	for _, key := range appconfig.SecretKeys() {
		e, gerr := w.config.GetSealedSecret(ctx, key)
		if errors.Is(gerr, shared.ErrNotFound) {
			continue
		}
		if gerr != nil {
			return fmt.Errorf("server config %s: %w", key, gerr)
		}
		s := slot{where: Unreadable{Kind: KindServerConfig, Ref: e.Key}, aad: secretbox.ServerConfigAAD(e.Key), value: e.Value}
		next, change, derr := w.decide(s, rep)
		if derr != nil {
			return derr
		}
		if change && write {
			if err := w.config.Set(ctx, e.Key, next); err != nil {
				return fmt.Errorf("server config %s: %w", e.Key, err)
			}
		}
	}
	return nil
}

func (w *Sweeper) sweepPlugins(ctx context.Context, write bool, rep *SweepReport) error {
	if w.plugins == nil {
		return nil
	}
	plugins, err := w.plugins.List(ctx)
	if err != nil {
		return fmt.Errorf("plugins: %w", err)
	}
	for _, p := range plugins {
		if p == nil || len(p.Config) == 0 {
			continue
		}
		keys := make([]string, 0, len(p.Config))
		for k := range p.Config {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var updated map[string]any
		for _, k := range keys {
			v, isStr := p.Config[k].(string)
			// A field no longer secret in the schema may still hold a sealed
			// value from before: it is reported but never decrypted to clear.
			if !isStr || (!plugin.IsSecretConfigField(p.ConfigSchema[k]) && !secretbox.IsSealed(v)) {
				continue
			}
			s := slot{where: Unreadable{Kind: KindPluginConfig, Ref: p.ID, Field: k, Label: p.Name}, aad: secretbox.PluginConfigAAD(p.ID, k), value: v}
			next, change, derr := w.decide(s, rep)
			if derr != nil {
				return derr
			}
			if change {
				if updated == nil {
					updated = maps.Clone(p.Config)
				}
				updated[k] = next
			}
		}
		if updated != nil && write {
			if err := w.plugins.UpdateConfig(ctx, p.ID, updated); err != nil {
				return fmt.Errorf("plugin %s config: %w", p.ID, err)
			}
		}
	}
	return nil
}

func (w *Sweeper) sweepLan(ctx context.Context, write bool, rep *SweepReport) error {
	if w.lan == nil {
		return nil
	}
	secrets, err := w.lan.ListSecrets(ctx)
	if err != nil {
		return fmt.Errorf("lan destinations: %w", err)
	}
	labels := w.pluginNames(ctx)
	for _, ls := range secrets {
		label := labels[ls.PluginID]
		switch {
		case label == "":
			label = ls.Label
		case ls.Label != "":
			label += " - " + ls.Label
		}
		s := slot{
			where: Unreadable{Kind: KindPluginLan, Ref: ls.PluginID, Field: ls.SourceID, Label: label},
			aad:   secretbox.PluginLanAAD(ls.PluginID, ls.SourceID), value: ls.Secret,
		}
		next, change, derr := w.decide(s, rep)
		if derr != nil {
			return derr
		}
		if change && write {
			if err := w.lan.SetSecret(ctx, ls.PluginID, ls.SourceID, next); err != nil {
				return fmt.Errorf("lan destination %s/%s: %w", ls.PluginID, ls.SourceID, err)
			}
		}
	}
	return nil
}

func (w *Sweeper) pluginNames(ctx context.Context) map[string]string {
	out := map[string]string{}
	if w.plugins == nil {
		return out
	}
	if ps, err := w.plugins.List(ctx); err == nil {
		for _, p := range ps {
			if p != nil {
				out[p.ID] = p.Name
			}
		}
	}
	return out
}

func (w *Sweeper) sweepWebhooks(ctx context.Context, write bool, rep *SweepReport) error {
	if w.webhooks == nil {
		return nil
	}
	hooks, err := w.webhooks.List(ctx)
	if err != nil {
		return fmt.Errorf("webhooks: %w", err)
	}
	for _, h := range hooks {
		if h == nil {
			continue
		}
		// Rewritten on a copy: the listed record is never altered in place.
		next := *h
		changed := false
		s := slot{where: Unreadable{Kind: KindWebhook, Ref: h.ID, Field: "secret", Label: h.Name}, aad: secretbox.WebhookSecretAAD(h.ID), value: h.Secret}
		sv, change, derr := w.decide(s, rep)
		if derr != nil {
			return derr
		}
		if change {
			next.Secret, changed = sv, true
		}
		names := make([]string, 0, len(h.Headers))
		for n := range h.Headers {
			names = append(names, n)
		}
		sort.Strings(names)
		headers := make(map[string]string, len(h.Headers))
		for _, n := range names {
			headers[n] = h.Headers[n]
			hs := slot{where: Unreadable{Kind: KindWebhook, Ref: h.ID, Field: "header:" + n, Label: h.Name}, aad: secretbox.WebhookHeaderAAD(h.ID, n), value: h.Headers[n]}
			hn, hc, herr := w.decide(hs, rep)
			if herr != nil {
				return herr
			}
			if hc {
				headers[n], changed = hn, true
			}
		}
		if changed && write {
			if len(h.Headers) > 0 {
				next.Headers = headers
			}
			if err := w.webhooks.Update(ctx, &next); err != nil {
				return fmt.Errorf("webhook %s: %w", h.ID, err)
			}
		}
	}
	return nil
}

// RunAtBoot runs the sweep and logs its outcome; it never fails the boot.
func (w *Sweeper) RunAtBoot(ctx context.Context) {
	rep, err := w.Run(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "secrets: boot sweep incomplete", slog.Any("err", err))
	}
	if rep.Sealed > 0 || rep.Resealed > 0 {
		slog.InfoContext(ctx, "secrets: stored secrets encrypted", slog.Int("sealed", rep.Sealed), slog.Int("resealed", rep.Resealed))
	}
	if !w.box.KeyOK() {
		slog.ErrorContext(ctx, "secrets: no master key, stored secrets stay as they are and new ones are refused", slog.String("err", w.box.KeyError()))
	}
	if len(rep.SealedUndeclared) > 0 {
		slog.WarnContext(ctx, "secrets: settings hold an encrypted value but are not declared secrets: their readers get the encrypted text, set them again",
			slog.Any("keys", rep.SealedUndeclared))
	}
	if n := len(rep.Unreadable); n > 0 {
		attrs := []any{slog.Int("count", n)}
		if w.box.KeyCreated() {
			attrs = append(attrs, slog.String("hint", "a new master key was created while secrets sealed with another one exist: restore the old key file or type them again"))
		}
		slog.WarnContext(ctx, "secrets: stored secrets cannot be decrypted and must be entered again", attrs...)
	}
}

// Status is the key state and the secrets the server cannot decrypt.
type Status struct {
	KeyOK      bool
	KeyError   string
	KeyID      string
	Unreadable []Unreadable
}

// Status reads the current state, live: a secret typed again drops off it.
func (w *Sweeper) Status(ctx context.Context) Status {
	st := Status{KeyOK: w.box.KeyOK(), KeyError: w.box.KeyError(), KeyID: w.box.KeyID()}
	list, err := w.Unreadable(ctx)
	if err != nil {
		slog.WarnContext(ctx, "secrets: status scan incomplete", slog.Any("err", err))
	}
	st.Unreadable = list
	return st
}
