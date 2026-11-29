package plugin

import "sync"

// APIVersionCurrent is the plugin API version without google.protobuf.Struct:
// payloads and free answers travel as JSON strings, dates as RFC 3339.
const APIVersionCurrent = "2"

// StructAPIRetiredIn is the first Evey version that refuses a plugin still on
// api_version "1" (the Struct fields then become reserved in the proto).
const StructAPIRetiredIn = "0.2.0"

// Answer is a plugin's reply to an Ask. The typed field matching the event
// asked comes first, then JSON (result_json, or the deprecated Struct result
// decoded when result_json is empty).
type Answer struct {
	// Handled is the plugin's own word that the event was its to answer.
	Handled       bool
	Metadata      *MetadataAnswer
	HistoryUsers  *HistoryUsersAnswer
	HistoryExport *HistoryExportAnswer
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
type HistoryUser struct {
	ID   string
	Name string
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

// APIUsage is what each started plugin showed of the plugin API: the version
// it declared and whether it still relies on the Struct fields. Memory only,
// reset at each start. A nil *APIUsage records nothing.
type APIUsage struct {
	mu sync.RWMutex
	m  map[string]apiUsageEntry
}

type apiUsageEntry struct {
	version    string
	deprecated bool
}

func NewAPIUsage() *APIUsage {
	return &APIUsage{m: map[string]apiUsageEntry{}}
}

// Declare records the version a plugin declared at start; anything other than
// the current version is deprecated.
func (u *APIUsage) Declare(pluginID, version string) {
	if u == nil {
		return
	}
	u.mu.Lock()
	u.m[pluginID] = apiUsageEntry{version: version, deprecated: version != APIVersionCurrent}
	u.mu.Unlock()
}

// MarkDeprecated records that the plugin used a Struct field.
func (u *APIUsage) MarkDeprecated(pluginID string) {
	if u == nil {
		return
	}
	u.mu.Lock()
	e := u.m[pluginID]
	e.deprecated = true
	u.m[pluginID] = e
	u.mu.Unlock()
}

// Get returns the declared version ("" before the plugin answered) and
// whether the plugin uses the deprecated API.
func (u *APIUsage) Get(pluginID string) (version string, deprecated bool) {
	if u == nil {
		return "", false
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	e := u.m[pluginID]
	return e.version, e.deprecated
}
