package plugin

import (
	"fmt"
	"sort"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

// SealConfigSecrets returns cfg with each secret field (by schema) encrypted,
// unless it is the value already stored. A nil box returns cfg unchanged.
func SealConfigSecrets(box shared.SecretBox, pluginID string, schema, stored, cfg map[string]any) (map[string]any, error) {
	if box == nil || len(cfg) == 0 {
		return cfg, nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		out[k] = v
		s, ok := v.(string)
		if !ok || s == "" || !IsSecretConfigField(schema[k]) {
			continue
		}
		if prev, had := stored[k].(string); had && prev == s {
			continue
		}
		sealed, err := box.Seal(secretbox.PluginConfigAAD(pluginID, k), s)
		if err != nil {
			return nil, err
		}
		out[k] = sealed
	}
	return out, nil
}

// SealKeptSecrets seals the clear values a config keeps across an update when
// the new schema marks their field secret. Sealed values stay as they are,
// even on a field the new schema no longer marks secret: they still open at
// the point of use. A nil box returns cfg unchanged.
func SealKeptSecrets(box shared.SecretBox, pluginID string, schema, cfg map[string]any) (map[string]any, error) {
	if box == nil || len(cfg) == 0 {
		return cfg, nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		out[k] = v
		s, ok := v.(string)
		if !ok || s == "" || secretbox.IsSealed(s) || !IsSecretConfigField(schema[k]) {
			continue
		}
		sealed, err := box.Seal(secretbox.PluginConfigAAD(pluginID, k), s)
		if err != nil {
			return nil, err
		}
		out[k] = sealed
	}
	return out, nil
}

// SealConfigValue encrypts one value the plugin writes (SetConfig) when its
// schema marks the field secret.
func SealConfigValue(box shared.SecretBox, pluginID string, schema map[string]any, key, value string) (string, error) {
	if box == nil || value == "" || !IsSecretConfigField(schema[key]) {
		return value, nil
	}
	return box.Seal(secretbox.PluginConfigAAD(pluginID, key), value)
}

// OpenConfigValue returns the clear value of one stored config entry, at the
// point of use. ok is false for a sealed value that cannot be decrypted.
func OpenConfigValue(box shared.SecretBox, pluginID, key string, v any) (string, bool) {
	s := fmt.Sprintf("%v", v)
	if box == nil || !secretbox.IsSealed(s) {
		return s, true
	}
	return box.Open(secretbox.PluginConfigAAD(pluginID, key), s)
}

// OpenConfig renders the config for the plugin process: every value as a
// string, sealed ones decrypted. One that cannot be decrypted is left out, as
// if unset, and named in the second result.
func OpenConfig(box shared.SecretBox, pluginID string, cfg map[string]any) (map[string]string, []string) {
	out := make(map[string]string, len(cfg))
	var unreadable []string
	for k, v := range cfg {
		plain, ok := OpenConfigValue(box, pluginID, k, v)
		if !ok {
			unreadable = append(unreadable, k)
			continue
		}
		out[k] = plain
	}
	sort.Strings(unreadable)
	return out, unreadable
}

// ConfigNeedsReentry lists the stored fields that cannot be decrypted.
func ConfigNeedsReentry(box shared.SecretBox, pluginID string, cfg map[string]any) []string {
	_, unreadable := OpenConfig(box, pluginID, cfg)
	return unreadable
}
