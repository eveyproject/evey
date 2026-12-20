package plugin

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type PluginKind string

const (
	KindTheme  PluginKind = "theme"
	KindPlugin PluginKind = "plugin"
)

type PluginStatus string

const (
	Stopped      PluginStatus = "stopped"
	Initializing PluginStatus = "initializing"
	Running      PluginStatus = "running"
	Error        PluginStatus = "error"
	Installed    PluginStatus = "installed"
)

type RuntimeStatus string

const (
	Tested      RuntimeStatus = "tested"
	Recommended RuntimeStatus = "recommended"
	Deprecated  RuntimeStatus = "deprecated"
)

type Plugin struct {
	ID          string
	Kind        PluginKind
	Name        string
	DisplayName DisplayName
	Version     string
	Description string
	Author      string
	Language    string
	Entrypoint  string
	InstallDir  string
	// WebRoot is the relative subdirectory inside InstallDir whose contents
	// are exposed via the public asset route. Required when Frontend is set;
	// any file outside that root cannot be requested by the iframe.
	WebRoot      string
	Capabilities []string
	Permissions  []string
	Frontend     []FrontModule
	// Sdui are the slots the plugin fills with a server-driven UI surface:
	// its backend answers "sdui.render" with a document the clients render
	// natively (internal/domain/sdui).
	Sdui []SduiSurface
	// PreferredUI is the manifest's preferred_ui: which of the two the
	// author wants drawn in a slot declared under both frontend and sdui.
	// Empty: the native surface.
	PreferredUI UIMode
	// UIMode is the administrator's choice for this plugin, which wins over
	// PreferredUI. Empty: the author's choice stands.
	UIMode       UIMode
	ConfigSchema map[string]any
	Config       map[string]any
	SourceHash   string
	Enabled      bool
	Status       PluginStatus
	ErrorMessage string
	InstalledAt  time.Time
	UpdatedAt    time.Time
	// ExternalFetch is the DNS whitelist for plugins with the "network" permission.
	// Only hostnames declared here are reachable inside the bwrap sandbox.
	ExternalFetch []string
	// LanRoutes are the calls the plugin may make on its LAN destination,
	// "METHOD /prefix" (see LanRouteAllowed). FetchLan refuses any other.
	LanRoutes []string
	// AnalysisReport captures the static-analysis output from the install step
	// so the admin can audit non-critical warnings (compiled binaries, symlinks,
	// base64 blobs, suspicious URLs) after the plugin is live. Nil on legacy rows.
	AnalysisReport *AnalysisReport
	// UpdateSource is the repository the plugin follows for its updates
	// (https://github.com/<owner>/<repo>); empty when it follows none.
	UpdateSource string
	// UpdateSourceID is that repository's permanent GitHub id, which the
	// releases are read by; 0 until it is known.
	UpdateSourceID int64
	// AutoUpdate lets a release of UpdateSource install without an admin when
	// nothing in it is new and sensitive. On by default.
	AutoUpdate bool
	// UpdateState is the last look at UpdateSource.
	UpdateState UpdateState
	// Signature holds the cosign verification result from install time.
	// Nil when CosignPolicy is "off" or no key is configured.
	Signature *SignatureStatus
	// PublisherKeyFingerprint pins the key that signed the installed version, so
	// an update must carry the same key. Empty when the installed version is
	// unsigned or invalid. PublisherKeyPEM is that key, kept to trust it offline.
	PublisherKeyFingerprint string
	PublisherKeyPEM         string
}

// IsTheme returns true when the plugin is a pure front-end theme (no backend runtime).
func (p *Plugin) IsTheme() bool { return p.Kind == KindTheme }

// PublicConfig returns the subset of the plugin's saved configuration that is
// safe to hand to the sandboxed front-end iframe and to non-admin callers of
// GET /plugins/{id}/config. Only keys declared in the manifest's config_schema
// are returned, minus any field marked secret - i.e. a field of type "password"
// or one carrying an explicit `secret: true`. Keys absent from the schema
// (ad-hoc values an admin may have stored) and secret keys (API keys, internal
// URLs) are withheld, so secrets never reach the browser where any authenticated
// user could read them. Admins read the full config via the admin endpoint.
func (p *Plugin) PublicConfig() map[string]any {
	out := make(map[string]any)
	if len(p.Config) == 0 {
		return out
	}
	for key, schema := range p.ConfigSchema {
		if IsSecretConfigField(schema) {
			continue
		}
		if v, ok := p.Config[key]; ok {
			out[key] = v
		}
	}
	return out
}

// IsSecretConfigField reports whether a config_schema entry describes a value
// that must not be exposed to any client, admin included: fields of type
// "password" or any field with an explicit `secret: true` flag. Entries arrive as map[string]any
// both from the manifest (YAML) and from the repo (JSONB), so the type
// assertion is safe on the runtime path; an unrecognised shape is treated as
// non-secret only because such a key would not have been settable via the
// schema-driven admin form in the first place.
func IsSecretConfigField(schema any) bool {
	m, ok := schema.(map[string]any)
	if !ok {
		return false
	}
	if t, ok := m["type"].(string); ok && strings.EqualFold(strings.TrimSpace(t), "password") {
		return true
	}
	if s, ok := m["secret"].(bool); ok {
		return s
	}
	return false
}

func (p *Plugin) Validate() error {
	if p.ID == "" {
		return errors.New("plugin requires an ID")
	}
	if p.Name == "" {
		return errors.New("plugin requires a name")
	}
	if p.Version == "" {
		return errors.New("plugin requires a version")
	}
	if p.Status != "" && !p.Status.IsValid() {
		return errors.New("plugin: invalid status")
	}
	if p.Kind == KindTheme {
		if p.Language != "" {
			return errors.New("plugin: theme must not have a language")
		}
		if p.Entrypoint != "" {
			return errors.New("plugin: theme must not have an entrypoint")
		}
		if len(p.Permissions) > 0 {
			return errors.New("plugin: theme must not declare permissions")
		}
	}
	return nil
}

// NewPluginFromManifest builds a freshly-installed Plugin record from
// a validated manifest. The installer mints the ID + sourceHash (those
// can't be derived from the manifest alone) and stamps timestamps.
// Status defaults to Stopped; Enabled to true. Use this over &Plugin{...}
// literals so Validate() is enforced before hitting the repo.
func NewPluginFromManifest(id, sourceHash string, manifest *PluginManifest) (*Plugin, error) {
	if manifest == nil {
		return nil, errors.New("plugin manifest required")
	}
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	lanRoutes, err := NormalizeLanRoutes(manifest.LanRoutes)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	p := &Plugin{
		ID:            id,
		Kind:          manifest.Kind,
		Name:          manifest.Name,
		DisplayName:   manifest.DisplayName,
		Version:       manifest.Version,
		Description:   manifest.Description,
		Author:        manifest.Author,
		Language:      manifest.Language,
		Entrypoint:    manifest.Entrypoint,
		WebRoot:       manifest.WebRoot,
		Capabilities:  manifest.Capabilities,
		Permissions:   manifest.Permissions,
		ConfigSchema:  manifest.ConfigSchema,
		Frontend:      manifest.Frontend,
		Sdui:          manifest.Sdui,
		PreferredUI:   manifest.PreferredUI,
		ExternalFetch: NormalizeExternalFetch(manifest.ExternalFetch),
		LanRoutes:     lanRoutes,
		Config:        make(map[string]any),
		AutoUpdate:    true,
		SourceHash:    sourceHash,
		Enabled:       true,
		Status:        Stopped,
		InstalledAt:   now,
		UpdatedAt:     now,
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return p, nil
}

// ExternalFetchHostRe is the grammar of a normalised external_fetch entry: a
// DNS name whose last label starts with a letter (no IP), optional port. The
// entries land in CSP source lists, so nothing else (quote, space, ';') passes.
var ExternalFetchHostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)*[a-z]([a-z0-9-]*[a-z0-9])?(:[0-9]{1,5})?$`)

// NormalizeExternalFetch reduces each external_fetch entry to the bare host
// (or "host:port", or "*.host" wildcard) the fetch allow-list compares against:
// a leading http:// or https://, any path and a trailing slash are dropped and
// the rest is lower-cased. Without it "https://api.example.com" would be stored
// raw and never match a request host. Blank entries are removed.
func NormalizeExternalFetch(entries []string) []string {
	if entries == nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, raw := range entries {
		e := strings.ToLower(strings.TrimSpace(raw))
		for _, scheme := range []string{"https://", "http://"} {
			if strings.HasPrefix(e, scheme) {
				e = e[len(scheme):]
				break
			}
		}
		if i := strings.IndexAny(e, "/?#"); i >= 0 {
			e = e[:i]
		}
		if e != "" {
			out = append(out, e)
		}
	}
	return out
}

func (s PluginStatus) IsValid() bool {
	switch s {
	case Stopped, Initializing, Running, Error, Installed:
		return true
	}
	return false
}

// IsStarted reports whether a runner process is (or should be) alive for this
// status. A plugin auto-started on install is persisted as Initializing until
// its IPC handshake completes and it flips to Running - and a plugin that never
// completes the handshake (a broken or hostile one) sits at Initializing with a
// live process indefinitely. Lifecycle transitions that must terminate the
// process (stop, disable, uninstall) have to cover BOTH states: gating them on
// Running alone leaked the Initializing-state process (the DB row and install
// dir were removed while the OS process kept running until the next restart).
func (s PluginStatus) IsStarted() bool {
	return s == Running || s == Initializing
}

const maxManifestNameRunes = 100

func (m *PluginManifest) Validate() error {
	if m.Name == "" {
		return errors.New("manifest requires a name")
	}
	// The name is the identifier an update is matched on and travels into
	// logs, notifications and webhooks: bounded and plain.
	if utf8.RuneCountInString(m.Name) > maxManifestNameRunes || !plainText(m.Name) {
		return fmt.Errorf("manifest: name must be at most %d characters, without control or format characters", maxManifestNameRunes)
	}
	if m.Version == "" {
		return errors.New("manifest requires a version")
	}
	if err := m.DisplayName.Validate(); err != nil {
		return err
	}
	switch m.Kind {
	case KindTheme:
		if m.Language != "" {
			return errors.New("manifest: theme must not have a language")
		}
		if m.Entrypoint != "" {
			return errors.New("manifest: theme must not have an entrypoint")
		}
		if len(m.Permissions) > 0 {
			return errors.New("manifest: theme must not declare permissions")
		}
	case KindPlugin:
		// Language check is intentionally delegated to the pluginrunner layer
		// where full manifest validation (semver, capabilities) is performed.
		if m.Entrypoint == "" {
			return errors.New("manifest requires an entrypoint")
		}
	default:
		return errors.New("manifest: kind is required (use 'plugin' or 'theme')")
	}
	if len(m.Frontend) > 0 {
		if m.WebRoot == "" {
			return errors.New("manifest: web_root is required when frontend is declared")
		}
		if err := validateWebRoot(m.WebRoot); err != nil {
			return err
		}
		for _, f := range m.Frontend {
			if !IsSlotAllowed(f.Slot) {
				return fmt.Errorf("manifest: frontend slot %q not allowed", f.Slot)
			}
			if err := validateSrcUnderWebRoot(m.WebRoot, f.Src); err != nil {
				return fmt.Errorf("manifest: frontend src %q: %w", f.Src, err)
			}
		}
	}
	if len(m.Frontend) == 0 && m.WebRoot != "" {
		// A plugin with native surfaces only may still serve pictures from
		// its web_root.
		if err := validateWebRoot(m.WebRoot); err != nil {
			return err
		}
	}
	return m.validateSdui()
}

// validateSdui checks the sdui list: a backend to answer, slots that take a
// native surface, each once. A slot may be declared under frontend too: the
// plugin then provides both, and one of the two is drawn (EffectiveUIMode).
func (m *PluginManifest) validateSdui() error {
	if !m.PreferredUI.Valid() {
		return fmt.Errorf("manifest: preferred_ui %q is not one of %q, %q, %q", m.PreferredUI, UIModeNative, UIModeWebview, UIModeAuto)
	}
	if len(m.Sdui) == 0 {
		return nil
	}
	if m.Kind != KindPlugin {
		return errors.New("manifest: sdui needs a backend (kind: plugin)")
	}
	seen := make(map[string]bool, len(m.Sdui))
	for _, s := range m.Sdui {
		switch {
		case !IsSduiSlot(s.Slot):
			return fmt.Errorf("manifest: sdui slot %q not allowed", s.Slot)
		case seen[s.Slot]:
			return fmt.Errorf("manifest: sdui slot %q declared twice", s.Slot)
		}
		seen[s.Slot] = true
	}
	return nil
}

// validateWebRoot rejects absolute paths, "..", or backslash separators.
// "." is allowed (means plugin root) but the pluginrunner layer warns.
func validateWebRoot(wr string) error {
	if strings.HasPrefix(wr, "/") {
		return errors.New("manifest: web_root must be a relative path")
	}
	if strings.Contains(wr, "\\") {
		return errors.New("manifest: web_root must not contain backslashes")
	}
	cleaned := filepath.Clean(wr)
	for _, seg := range strings.Split(cleaned, string(filepath.Separator)) {
		if seg == ".." {
			return errors.New("manifest: web_root must not contain '..' segments")
		}
	}
	return nil
}

// validateSrcUnderWebRoot ensures src has webRoot as a path prefix after Clean.
func validateSrcUnderWebRoot(webRoot, src string) error {
	cleanRoot := filepath.Clean(webRoot)
	cleanSrc := filepath.Clean(src)
	if cleanRoot == "." {
		return nil // plugin root - anything under it is allowed
	}
	prefix := cleanRoot + string(filepath.Separator)
	if cleanSrc != cleanRoot && !strings.HasPrefix(cleanSrc, prefix) {
		return fmt.Errorf("src must be under web_root %q", webRoot)
	}
	return nil
}

type FrontModule struct {
	Slot string `yaml:"slot" json:"slot"`
	Src  string `yaml:"src" json:"src"`
}

// SduiSurface declares that the plugin's backend provides the server-driven
// UI document of one slot.
type SduiSurface struct {
	Slot string `yaml:"slot" json:"slot"`
}

// HasSduiSlot reports whether the plugin declares an SDUI surface in slot.
func (p *Plugin) HasSduiSlot(slot string) bool {
	for _, s := range p.Sdui {
		if s.Slot == slot {
			return true
		}
	}
	return false
}

// SlotNames lists the slots a plugin fills, the way the consent screens name
// them: a frame's slot by its name, an SDUI surface as "sdui:<slot>".
func SlotNames(frontend []FrontModule, sdui []SduiSurface) []string {
	names := make([]string, 0, len(frontend)+len(sdui))
	for _, f := range frontend {
		names = append(names, f.Slot)
	}
	for _, s := range sdui {
		names = append(names, "sdui:"+s.Slot)
	}
	return names
}

// UIMode names one of the two ways a plugin's slot is drawn.
type UIMode string

const (
	// UIModeNative draws the SDUI surface, with the client's own components.
	UIModeNative UIMode = "native"
	// UIModeWebview draws the frontend module, in a frame.
	UIModeWebview UIMode = "webview"
	// UIModeAuto draws the frontend module where the device holds it and
	// the SDUI surface elsewhere: each client decides, from what it knows
	// of the device and from how the module ran on it. A client that knows
	// nothing of it draws the frontend module.
	UIModeAuto UIMode = "auto"
)

// Valid reports whether m is empty (no choice) or one of the modes.
func (m UIMode) Valid() bool {
	return m == "" || m == UIModeNative || m == UIModeWebview || m == UIModeAuto
}

// DualSlots lists the slots the plugin declares under both frontend and
// sdui, in the order of the sdui list. Only these have a mode to choose.
func (p *Plugin) DualSlots() []string {
	framed := make(map[string]bool, len(p.Frontend))
	for _, f := range p.Frontend {
		framed[f.Slot] = true
	}
	var dual []string
	for _, s := range p.Sdui {
		if framed[s.Slot] {
			dual = append(dual, s.Slot)
		}
	}
	return dual
}

// EffectiveUIMode is the mode drawn in the plugin's dual slots: the
// administrator's choice, else the author's, else the native surface, which
// every client can draw.
func (p *Plugin) EffectiveUIMode() UIMode {
	switch {
	case p.UIMode != "":
		return p.UIMode
	case p.PreferredUI != "":
		return p.PreferredUI
	default:
		return UIModeNative
	}
}

// SplitByUIMode sorts what the plugin declares into what a client draws and
// what it holds back. A slot declared once is always drawn. Of a dual slot,
// the frame is drawn in webview and auto modes and the surface in native
// mode; the other one is held back, for a client that cannot draw the first
// (or, in auto mode, that finds the device does not hold the frame).
func (p *Plugin) SplitByUIMode() (frontend []FrontModule, sdui []SduiSurface, heldFrontend []FrontModule, heldSdui []SduiSurface) {
	dual := make(map[string]bool)
	for _, slot := range p.DualSlots() {
		dual[slot] = true
	}
	mode := p.EffectiveUIMode()
	webview := mode == UIModeWebview || mode == UIModeAuto
	for _, f := range p.Frontend {
		if dual[f.Slot] && !webview {
			heldFrontend = append(heldFrontend, f)
			continue
		}
		frontend = append(frontend, f)
	}
	for _, s := range p.Sdui {
		if dual[s.Slot] && webview {
			heldSdui = append(heldSdui, s)
			continue
		}
		sdui = append(sdui, s)
	}
	return frontend, sdui, heldFrontend, heldSdui
}

type PluginManifest struct {
	Name           string         `yaml:"name"`
	DisplayName    DisplayName    `yaml:"display_name"`
	Kind           PluginKind     `yaml:"kind"`
	Version        string         `yaml:"version"`
	Description    string         `yaml:"description"`
	Author         string         `yaml:"author"`
	Language       string         `yaml:"language"`
	Entrypoint     string         `yaml:"entrypoint"`
	WebRoot        string         `yaml:"web_root"`
	Capabilities   []string       `yaml:"capabilities"`
	Permissions    []string       `yaml:"permissions"`
	MinEveyVersion string         `yaml:"min_evey_version"`
	ConfigSchema   map[string]any `yaml:"config_schema"`
	Frontend       []FrontModule  `yaml:"frontend"`
	Sdui           []SduiSurface  `yaml:"sdui"`
	// PreferredUI: "native" or "webview", for the slots declared under both
	// frontend and sdui.
	PreferredUI   UIMode   `yaml:"preferred_ui"`
	ExternalFetch []string `yaml:"external_fetch"`
	// LanRoutes: what the plugin calls on its LAN destination, "POST /api/v3/movie".
	LanRoutes []string `yaml:"lan_routes"`
}

// PluginFinding is a single static-analysis finding with full detail.
// Stored in AnalysisReport.RawFindings and persisted as part of the analysis_report
// JSONB column, so full finding detail survives server restarts.
type PluginFinding struct {
	Category    string
	Severity    string // "CRITICAL", "WARNING", "INFO"
	File        string
	Line        int
	Description string
}

type AnalysisReport struct {
	Safe        bool
	Issues      []string        // pre-formatted "[SEVERITY] file:line - description (pattern)"
	Categories  []string        // unique finding categories - used by the installer to gate native-binary opt-in
	RawFindings []PluginFinding // per-finding detail: populated at install time, used for dashboard
	URLs        []ExtractedURL
	FileCount   int
}

// HasCategory returns true if the report contains at least one finding
// whose category matches the argument. Used by the installer to decide
// whether a plugin needs an explicit opt-in permission for compiled
// binaries or embedded archives.
func (r *AnalysisReport) HasCategory(cat string) bool {
	for _, c := range r.Categories {
		if c == cat {
			return true
		}
	}
	return false
}

// HasWarningCategory returns true if the report contains at least one
// WARNING-severity finding for the given category (and no CRITICAL finding
// for that category - CRITICAL findings are already handled by Safe=false).
// Used by the installer to escalate specific warning categories to blocking.
func (r *AnalysisReport) HasWarningCategory(cat string) bool {
	for _, f := range r.RawFindings {
		if f.Category == cat && f.Severity == "WARNING" {
			return true
		}
	}
	return false
}

type ExtractedURL struct {
	URL  string
	File string
	Line int
	Type string // "literal", "template", "concatenation"
}

type PluginRuntime struct {
	ID       string
	Language string
	Version  string
	Status   RuntimeStatus
	Notes    string
	TestedAt time.Time
}
