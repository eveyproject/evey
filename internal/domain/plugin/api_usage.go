package plugin

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
)

// Answer is a plugin's reply to an Ask. The typed field matching the event
// asked comes first, then JSON (result_json, or the deprecated Struct result
// decoded when result_json is empty).
type Answer struct {
	// Handled is the plugin's own word that the event was its to answer.
	Handled        bool
	Metadata       *MetadataAnswer
	HistoryUsers   *HistoryUsersAnswer
	HistoryExport  *HistoryExportAnswer
	RequestFulfill *RequestFulfillAnswer
	// JSON is the untyped answer; nil when the plugin sent none.
	JSON map[string]any
	// LegacyStruct: JSON came from the deprecated Struct result.
	LegacyStruct bool
}

// MetadataText is one locale's texts in a metadata answer.
type MetadataText struct {
	Locale   string
	Title    string
	Overview string
	Tagline  string
}

// MetadataAnswer is the typed answer to "metadata.request".
type MetadataAnswer struct {
	Texts []MetadataText
}

// HistoryUser is one user of a history source server.
// AvatarBase64 and the languages are as the plugin sent them; the import
// checks the picture and normalizes the languages before using them.
type HistoryUser struct {
	ID               string
	Name             string
	AvatarBase64     string
	AudioLanguage    string
	SubtitleLanguage string
	SubtitleMode     string
	// Parental limits on the source: HasParentalLimit with ParentalMaxAge,
	// and the blocked tags.
	HasParentalLimit bool
	ParentalMaxAge   int
	BlockedTags      []string
	// AllLibraries, or the libraries the user may see on the source.
	AllLibraries bool
	Libraries    []SourceLibrary
}

// SourceLibrary is a library of a history source server: its name and root
// paths as the source sees them.
type SourceLibrary struct {
	Name  string
	Paths []string
}

// HistoryUsersAnswer is the typed answer to "history.users".
type HistoryUsersAnswer struct {
	Users []HistoryUser
	Error string
}

// HistoryExportAnswer is the typed answer to "history.export".
type HistoryExportAnswer struct {
	Sent  int
	Error string
}

// ErrNotDelivered: an Ask that never left the host (the plugin is not
// running, or its event could not be built). Any other Ask error may have
// reached the plugin.
var ErrNotDelivered = errors.New("event not delivered to the plugin")

// RequestFulfillAnswer is the typed answer to "request.fulfill", as sent;
// the caller bounds and cleans the texts.
type RequestFulfillAnswer struct {
	Accepted    bool
	ExternalRef string
	Message     string
}

// Deprecated plugin API fields a plugin can send, and what replaces each.
// The host fills both forms of what it sends itself, so only these are
// seen.
const (
	FieldEventResponseResult = "EventResponse.result"
	FieldEmitEventPayload    = "EmitEventRequest.payload"
)

// DeprecatedFieldReplacement names the field to use instead of a deprecated one.
var DeprecatedFieldReplacement = map[string]string{
	FieldEventResponseResult: "a typed result (metadata, history_users, history_export, request_fulfill) or result_json",
	FieldEmitEventPayload:    "payload_json",
}

// APIUsage records, per plugin, the deprecated API fields it sent since it
// last started. Memory only. A nil *APIUsage records nothing.
type APIUsage struct {
	mu sync.RWMutex
	m  map[string][]string
}

func NewAPIUsage() *APIUsage {
	return &APIUsage{m: map[string][]string{}}
}

// Reset forgets a plugin's record; called when it starts.
func (u *APIUsage) Reset(pluginID string) {
	if u == nil {
		return
	}
	u.mu.Lock()
	delete(u.m, pluginID)
	u.mu.Unlock()
}

// MarkDeprecated records that the plugin sent a deprecated field. first is
// true the first time since the plugin started, so the caller logs once.
func (u *APIUsage) MarkDeprecated(pluginID, field string) (first bool) {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if slices.Contains(u.m[pluginID], field) {
		return false
	}
	u.m[pluginID] = append(u.m[pluginID], field)
	return true
}

// Use records a deprecated field the plugin sent and logs a WARN naming the
// plugin, the field and its replacement, once per field since the plugin
// started (an event a plugin emits often would flood the log otherwise).
func (u *APIUsage) Use(ctx context.Context, pluginID, field string) {
	if !u.MarkDeprecated(pluginID, field) {
		return
	}
	slog.WarnContext(ctx, "plugin uses a deprecated plugin API field",
		slog.String("plugin", pluginID),
		slog.String("field", field),
		slog.String("use_instead", DeprecatedFieldReplacement[field]))
}

// Fields returns the deprecated fields the plugin sent, sorted.
func (u *APIUsage) Fields(pluginID string) []string {
	if u == nil {
		return nil
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	out := slices.Clone(u.m[pluginID])
	slices.Sort(out)
	return out
}
