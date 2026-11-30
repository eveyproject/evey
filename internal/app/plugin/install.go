package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/id"
	"github.com/eveyproject/evey/internal/pkg/themejs"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// install.go holds the plugin install/upgrade write pipeline: source download,
// manifest validation, integrity + signature checks, staged extraction, static
// security analysis, the atomic swap-into-place and runner start. Every stage
// is a method so InstallPlugin reads as an orchestration and each check is
// independently testable.

// uninstallRetryDelays are the back-off intervals used between attempts to
// move the live dir aside during the in-place upgrade swap. Three attempts
// total (initial + two retries).
var uninstallRetryDelays = [2]time.Duration{500 * time.Millisecond, 2 * time.Second}

// upgradeBackupSuffix names the dir the live version is renamed to while an
// upgrade is swapped in. CleanupOrphans restores it if the swap never finished.
const upgradeBackupSuffix = ".old"

// nativeBinaryPerm is the manifest permission a plugin must declare to
// be allowed to ship compiled binaries or embedded archives. Without it
// the installer rejects any plugin that the static analyzer flagged
// with `compiled_binary` or `embedded_archive` categories - opaque blobs
// the regex scanner cannot inspect.
const nativeBinaryPerm = "native-binary"

// gpuPermission is the manifest permission that grants a plugin the GPU render
// node. It is the highest-risk permission Evey exposes: a render fd is a direct
// kernel-driver ioctl surface and a per-GPU (not per-tenant) memory boundary
// shared with Evey's own transcoder. The installer surfaces a loud, specific
// CRITICAL warning at preview so the admin's grant is informed and deliberate.
const gpuPermission = "hardware.gpu"

// gpuPermissionWarning is shown at install/update preview whenever a plugin
// declares hardware.gpu, so the admin consents to the residual risk explicitly.
const gpuPermissionWarning = "[CRITICAL] permission hardware.gpu - grants the GPU render node: a kernel-driver attack surface and a GPU-memory boundary SHARED with the transcoder (cross-process memory leak possible on AMD/Apple/Qualcomm GPUs; a hung GPU can stall transcoding). Grant ONLY to first-party / trusted plugins; never to an untrusted source. See docs/plugins.md."

// PluginBlockedError is returned by InstallPlugin when the static analyzer
// rejects a plugin for CRITICAL security findings. It carries the structured
// data the http layer needs: the pre-formatted Issues strings (kept for
// backwards-compat with the admin UI which already renders them) AND the
// deduplicated Categories list (machine-readable enums like "shell_exec",
// "sandbox_escape", etc.) which the security-spec test asserts against.
//
// Other "plugin blocked: ..." returns (analyzer-failed, theme.js scanner,
// native-binary opt-in, escalated warnings) do NOT use this type because they
// don't have a per-finding category list - the http handler falls back to its
// existing string-parsing path for those.
type PluginBlockedError struct {
	Issues     []string
	Categories []string
}

// Refusal sentinels: the archive or its address is the problem, not the
// server. The API maps them to the caller's fault with the reason attached;
// anything else on the install path stays a sanitized internal error.
var (
	ErrInvalidManifest   = errors.New("invalid plugin manifest")
	ErrServerTooOld      = errors.New("plugin requires a newer server")
	ErrHashMismatch      = errors.New("plugin hash mismatch")
	ErrSourceUnavailable = errors.New("plugin source unavailable")
	// ErrInsecureSource: a plugin is fetched over https only. Over plain
	// http anyone on the path can swap the archive the admin previews and
	// installs, and an unsigned plugin has nothing else to catch it.
	ErrInsecureSource = errors.New("a plugin is only downloaded over https")
	// ErrNotALink: an admin request names its source by an https link (or
	// uploads the archive). A path on the server is for the server's own
	// callers, never for a value that came over the API.
	ErrNotALink = errors.New("the plugin source must be an https:// link or an uploaded archive")
	// ErrVersionNotNewer: the archive carries the installed version or an
	// older one. Wrapped in a *VersionNotNewerError naming both versions.
	ErrVersionNotNewer = errors.New("plugin version is not newer than the installed one")
)

// VersionNotNewerError is an update refused because its version is not above
// the installed one.
type VersionNotNewerError struct {
	Installed string
	Candidate string
}

func (e *VersionNotNewerError) Error() string {
	return fmt.Sprintf("plugin already installed at version %s, new version must be higher (got %s)", e.Installed, e.Candidate)
}

func (e *VersionNotNewerError) Is(target error) bool { return target == ErrVersionNotNewer }

// Same reports whether the archive carries the installed version itself, as
// opposed to an older one.
func (e *VersionNotNewerError) Same() bool { return CompareSemver(e.Candidate, e.Installed) == 0 }

// CheckRequestedSource is the gate for a source that came over the API: an
// https link, nothing else. Every admin entry point that takes a source
// (install, preview, update preview, update) calls it before the installer
// sees the value, since the installer also reads server paths for the
// upload route and the demo bundles.
func CheckRequestedSource(source string) error {
	raw, _, _ := strings.Cut(strings.TrimSpace(source), "#")
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Scheme == "" || u.Host == "":
		return ErrNotALink
	case !strings.EqualFold(u.Scheme, "https"):
		return ErrInsecureSource
	}
	return nil
}

func (e *PluginBlockedError) Error() string {
	return fmt.Sprintf("plugin blocked: critical security issues found: %v", e.Issues)
}

// downloadIfURL detects if source is an HTTP(S) URL, downloads it into a
// temp file with a 100 MB limit and returns the local path + cleanup func.
// The fragment "#sha256:<hex>" is parsed as the expected hash if present and
// stripped from the URL before the download.
// For local paths, returns source unchanged + noop cleanup + "" hash.
func (s *InstallerService) downloadIfURL(ctx context.Context, source string) (localPath, expectedHash string, cleanup func(), err error) {
	cleanup = func() {}

	// Read the way CheckRequestedSource reads it: a link it let through must
	// never be taken for a path on the server here.
	source = strings.TrimSpace(source)

	// Parse optional "#sha256:<hex>" fragment.
	rawURL, fragment, _ := strings.Cut(source, "#")
	if h, ok := strings.CutPrefix(fragment, "sha256:"); ok {
		expectedHash = h
		source = rawURL
	}

	const httpsScheme = "https://"
	lower := strings.ToLower(source)
	if strings.HasPrefix(lower, "http://") {
		err = ErrInsecureSource
		return
	}
	if !strings.HasPrefix(lower, httpsScheme) {
		localPath = source
		return
	}
	source = httpsScheme + source[len(httpsScheme):]

	req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if reqErr != nil {
		err = fmt.Errorf("build download request: %w", reqErr)
		return
	}
	req.Header.Set("User-Agent", "evey-plugin-installer/1.0")

	resp, doErr := s.httpClient.Do(req)
	if doErr != nil {
		err = fmt.Errorf("download plugin: %w", doErr)
		return
	}
	defer resp.Body.Close()
	// A redirect is followed by the client; landing on plain http would
	// hand back bytes nothing protected on the way.
	if resp.Request != nil && resp.Request.URL.Scheme != "https" {
		err = ErrInsecureSource
		return
	}
	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("download plugin: HTTP %d", resp.StatusCode)
		return
	}

	tmp, tmpErr := os.CreateTemp("", "evey-plugin-dl-*.zip")
	if tmpErr != nil {
		err = fmt.Errorf("create temp file: %w", tmpErr)
		return
	}
	localPath = tmp.Name()
	cleanup = func() {
		tmp.Close()
		os.Remove(localPath)          //nolint:errcheck
		os.Remove(localPath + ".sig") //nolint:errcheck
	}

	const maxBytes = 100 << 20 // 100 MB
	if _, cpErr := io.Copy(tmp, io.LimitReader(resp.Body, maxBytes+1)); cpErr != nil {
		cleanup()
		cleanup = func() {}
		localPath = ""
		err = fmt.Errorf("write plugin download: %w", cpErr)
		return
	}
	if fi, statErr := tmp.Stat(); statErr == nil && fi.Size() > maxBytes {
		cleanup()
		cleanup = func() {}
		localPath = ""
		err = fmt.Errorf("plugin zip exceeds 100 MB limit")
		return
	}
	tmp.Close()
	s.fetchDetachedSignature(ctx, source, localPath+".sig")
	return
}

// maxSignatureBytes bounds a downloaded detached signature (a base64 ECDSA
// signature is ~100 bytes).
const maxSignatureBytes = 64 << 10

// fetchDetachedSignature downloads "<source>.sig" beside the downloaded ZIP so
// the verifier finds it where it finds an uploaded one. Best-effort and through
// the same SSRF-safe client as the ZIP: a 404 means "unsigned", not an error,
// and any failure leaves no file behind.
func (s *InstallerService) fetchDetachedSignature(ctx context.Context, source, dest string) {
	if s.sigVerifier == nil {
		return
	}
	u, err := url.Parse(source)
	if err != nil {
		return
	}
	u.Path += ".sig"
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "evey-plugin-installer/1.0")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		slog.DebugContext(ctx, "plugin signature download failed, treating the plugin as unsigned", slog.Any("err", err))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request == nil || resp.Request.URL.Scheme != "https" {
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSignatureBytes+1))
	if err != nil || len(data) > maxSignatureBytes {
		return
	}
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		slog.WarnContext(ctx, "plugin signature download could not be stored", slog.Any("err", err))
	}
}

func (s *InstallerService) InstallPlugin(ctx context.Context, source string) (*plugin.Plugin, error) {
	ctx, span := tracing.StartSpan(ctx, "app.plugin.InstallPlugin")
	defer span.End()

	source, follow, err := s.resolveInstallSource(ctx, source)
	if err != nil {
		return nil, err
	}
	localPath, expectedHash, cleanupDL, dlErr := s.downloadIfURL(ctx, source)
	defer cleanupDL()
	if dlErr != nil {
		return nil, fmt.Errorf("resolve plugin source: %w: %w", ErrSourceUnavailable, dlErr)
	}
	p, err := s.installLocalZip(ctx, localPath, expectedHash)
	if err != nil {
		return nil, err
	}
	s.followRepository(ctx, p, follow)
	return p, nil
}

// installLocalZip runs the whole install pipeline (manifest, integrity and
// signature, extraction, static analysis, swap) on an already-local zip, so a
// caller that hashed a download installs those exact bytes, never a re-fetch.
func (s *InstallerService) installLocalZip(ctx context.Context, zipPath, expectedHash string) (*plugin.Plugin, error) {
	s.installMu.Lock()
	defer s.installMu.Unlock()

	manifest, err := s.parseAndValidateManifest(zipPath)
	if err != nil {
		return nil, err
	}

	existing, err := s.resolveExistingPlugin(ctx, manifest)
	if err != nil {
		return nil, err
	}
	if expErr := checkUpdateExpectation(ctx, existing); expErr != nil {
		return nil, expErr
	}

	sourceHash, sigStatus, err := s.verifyPluginIntegrity(ctx, zipPath, expectedHash, existing)
	if err != nil {
		return nil, err
	}

	p, err := s.buildPluginRecord(existing, sourceHash, manifest, sigStatus)
	if err != nil {
		return nil, err
	}

	finalDir, stagingDir, err := s.extractPluginToStaging(p, existing, zipPath)
	if err != nil {
		return nil, err
	}

	// installOK gates the deferred cleanup: any error return after this point
	// removes the STAGING dir, ensuring no orphaned dirs accumulate from failed
	// installs. Once the validated staging dir has been swapped into finalDir
	// (swapped=true) the deferred cleanup must not touch it - that would delete
	// the just-installed plugin.
	installOK := false
	swapped := false
	defer func() {
		if !installOK && !swapped && p.InstallDir != "" && s.fs != nil {
			s.fs.RemoveAll(p.InstallDir) //nolint:errcheck
		}
	}()

	if err = s.validateStagedPlugin(ctx, p); err != nil {
		return nil, err
	}

	swapped, err = s.swapAndPersistPlugin(ctx, p, existing, stagingDir, finalDir)
	if err != nil {
		return nil, err
	}
	s.settleUpdateState(ctx, p)

	if startFailed := s.startPluginAndUpdateStatus(ctx, p); startFailed {
		installOK = true
		return p, nil
	}

	evtInstalled := plugin.PluginInstalled{PluginID: p.ID, Name: p.Name, OccurredAt: time.Now()}
	if err := s.events.Publish(ctx, evtInstalled); err != nil {
		slog.WarnContext(ctx, "publish event", slog.String("event", evtInstalled.EventName()), slog.Any("err", err))
	}
	installOK = true
	return p, nil
}

// parseAndValidateManifest parses the plugin manifest from zipPath, validates
// it, and fails fast if the host image cannot run its entrypoint (launcher
// missing, or the interpreter of a shipped script). Themes have no backend
// and bypass the runtime check. The checker is
// optional - callers that don't wire it (legacy tests) keep the previous
// behaviour.
func (s *InstallerService) parseAndValidateManifest(zipPath string) (*plugin.PluginManifest, error) {
	manifest, err := s.parser.Parse(zipPath)
	if err != nil {
		return nil, fmt.Errorf("parse manifest: %w: %w", ErrInvalidManifest, err)
	}
	if err := manifest.Validate(); err != nil {
		return nil, fmt.Errorf("invalid manifest: %w: %w", ErrInvalidManifest, err)
	}
	if err := s.checkMinEveyVersion(manifest); err != nil {
		return nil, err
	}

	if s.runtimes != nil && manifest.Kind != plugin.KindTheme {
		if err := s.runtimes.CheckEntrypoint(zipPath, manifest.Language, manifest.Entrypoint); err != nil {
			return nil, fmt.Errorf(
				"plugin (language %q, entrypoint %q) cannot run on this image: %w; script interpreters available: %v - the default image (no tag suffix) ships python, nodejs, php, ruby and lua, the -lean and -nodejs variants fewer, and any other runtime is added to the image (docker/Dockerfile.plugins.example)",
				manifest.Language, manifest.Entrypoint, err, s.runtimes.Available(),
			)
		}
	}
	return manifest, nil
}

// resolveExistingPlugin looks up an already-installed plugin with the same
// name and, if found, enforces the downgrade and permission-escalation
// guards. Returns nil, nil when no plugin with this name is installed yet.
func (s *InstallerService) resolveExistingPlugin(ctx context.Context, manifest *plugin.PluginManifest) (*plugin.Plugin, error) {
	existing, getErr := s.plugins.GetByName(ctx, manifest.Name)
	if getErr != nil && !errors.Is(getErr, shared.ErrNotFound) {
		// A real lookup failure must not be treated as "no existing plugin":
		// that would skip the downgrade and permission-escalation guards and
		// let a fresh install silently clobber an already-installed one.
		return nil, fmt.Errorf("look up existing plugin %q: %w", manifest.Name, getErr)
	}
	if existing != nil {
		cmp := CompareSemver(manifest.Version, existing.Version)
		if cmp <= 0 {
			return nil, &VersionNotNewerError{Installed: existing.Version, Candidate: manifest.Version}
		}
		if !allowPermissionEscalation(ctx) {
			if err := checkPermissionEscalation(manifest, existing); err != nil {
				return nil, err
			}
		}
		// In-place upgrade: reuse the existing id and Update the row (below)
		// instead of delete+recreate. plugin_data (per-user/profile config)
		// FK-cascades on plugins(id) ON DELETE, so deleting the row would
		// silently wipe every user's/profile's settings on every update. The new
		// version is staged in a sibling dir and validated there; only once it
		// passes every check do we tear down the old runtime and swap it in (see
		// the swap below), so a FAILED upgrade rolls back to the old version with
		// its files, row and config fully intact.
		slog.InfoContext(ctx, "upgrading plugin in place", slog.String("name", manifest.Name),
			slog.String("id", existing.ID), slog.String("from", existing.Version), slog.String("to", manifest.Version))
	}
	return existing, nil
}

// verifyPluginIntegrity hashes the plugin zip (checking it against
// expectedHash when the source URL carried a "#sha256:" fragment) and runs
// cosign signature verification. Policy controls whether a verification
// failure blocks the install; independently of policy, an update whose signing
// key differs from the one pinned on the installed version (or that is no
// longer validly signed) is refused unless the admin accepted the new publisher.
func (s *InstallerService) verifyPluginIntegrity(ctx context.Context, zipPath, expectedHash string, existing *plugin.Plugin) (sourceHash string, sigStatus *plugin.SignatureStatus, err error) {
	sourceHash, hashErr := hashFile(zipPath)
	if hashErr != nil {
		return "", nil, fmt.Errorf("hash plugin file: %w", hashErr)
	}
	if expectedHash != "" && sourceHash != expectedHash {
		return "", nil, fmt.Errorf("%w: expected %s, got %s", ErrHashMismatch, expectedHash, sourceHash)
	}

	if s.sigVerifier != nil {
		sigStatus, err = s.candidateSignatureStatus(ctx, zipPath, existing)
		if err != nil {
			// Only reached when policy is "enforce" and verification failed.
			return "", nil, fmt.Errorf("plugin blocked: %w", err)
		}
	}
	if sigStatus != nil && existing != nil {
		sigStatus.ApplyContinuity(existing.PublisherKeyFingerprint)
		if !acceptNewPublisher(ctx) {
			switch sigStatus.Continuity {
			case plugin.ContinuityChanged:
				return "", nil, ErrPublisherChanged
			case plugin.ContinuityLost:
				return "", nil, ErrSignatureLost
			}
		}
	}
	return sourceHash, sigStatus, nil
}

// checkMinEveyVersion refuses a plugin whose min_evey_version is above the
// running server's. An unknown server version (unset, or a dev build that is
// not semver) checks nothing rather than refusing every plugin.
func (s *InstallerService) checkMinEveyVersion(m *plugin.PluginManifest) error {
	server := strings.TrimPrefix(strings.TrimSpace(s.serverVersion), "v")
	minVersion := strings.TrimPrefix(strings.TrimSpace(m.MinEveyVersion), "v")
	if minVersion == "" || server == "" || server[0] < '0' || server[0] > '9' {
		return nil
	}
	if CompareSemver(minVersion, server) > 0 {
		return fmt.Errorf("%w: %s needs Evey %s, this server is %s", ErrServerTooOld, m.Name, m.MinEveyVersion, s.serverVersion)
	}
	return nil
}

// signatureInspector computes a signature status regardless of policy.
type signatureInspector interface {
	InspectSignature(ctx context.Context, zipPath, sigPath string) *plugin.SignatureStatus
}

// candidateSignatureStatus is VerifySignature, except that a plugin pinned to
// a publisher key is still inspected when the policy is off: "off" stops a bad
// signature from blocking an install, not the key-continuity guard.
func (s *InstallerService) candidateSignatureStatus(ctx context.Context, zipPath string, existing *plugin.Plugin) (*plugin.SignatureStatus, error) {
	st, err := s.sigVerifier.VerifySignature(ctx, zipPath, "")
	if st == nil && err == nil && existing != nil && existing.PublisherKeyFingerprint != "" {
		if in, ok := s.sigVerifier.(signatureInspector); ok {
			st = in.InspectSignature(ctx, zipPath, "")
		}
	}
	return st, err
}

// buildPluginRecord constructs the domain plugin.Plugin from the parsed
// manifest, reusing the existing id (and carrying over server-level config +
// enabled state) on an upgrade, or minting a fresh id for a new install.
func (s *InstallerService) buildPluginRecord(existing *plugin.Plugin, sourceHash string, manifest *plugin.PluginManifest, sigStatus *plugin.SignatureStatus) (*plugin.Plugin, error) {
	// Reuse the id on upgrade so the row can be Updated in place (keeping
	// plugin_data); mint a fresh one only for a genuinely new install.
	pluginID := id.New("plg-")
	if existing != nil {
		pluginID = existing.ID
	}
	p, err := plugin.NewPluginFromManifest(pluginID, sourceHash, manifest)
	if err != nil {
		return nil, fmt.Errorf("build plugin: %w", err)
	}

	// Defense-in-depth: a kind:plugin without a backend language is nonsensical -
	// use kind:theme for front-only customization.
	if p.Kind == plugin.KindPlugin && p.Language == "" {
		return nil, errors.New("kind:plugin requires a backend; for front-only customization use kind:theme")
	}

	p.Signature = sigStatus
	switch {
	case sigStatus == nil && existing != nil:
		// Policy off: nothing was checked, so the pin made while it was on stays.
		p.PublisherKeyFingerprint, p.PublisherKeyPEM = existing.PublisherKeyFingerprint, existing.PublisherKeyPEM
	case sigStatus != nil && sigStatus.Verified:
		p.PublisherKeyFingerprint, p.PublisherKeyPEM = sigStatus.KeyFingerprint, sigStatus.KeyPEM
	}

	if existing != nil {
		// Carry the server-level config the admin set and the enabled state
		// across the update - the manifest resets Config to empty and Enabled to
		// true. (Per-user/profile config lives in plugin_data and is preserved by
		// the reused id.) The new ConfigSchema still comes from the manifest, so
		// added fields appear; unchanged fields keep their stored values.
		p.Config = existing.Config
		p.Enabled = existing.Enabled
		// A field the new schema marks secret is stored sealed from this
		// write on; without a key the update is refused before anything moves.
		sealed, sealErr := plugin.SealKeptSecrets(s.box, p.ID, p.ConfigSchema, p.Config)
		if sealErr != nil {
			return nil, fmt.Errorf("seal plugin config: %w", sealErr)
		}
		p.Config = sealed
		// The repository it follows is the admin's choice, which the upgrade
		// keeps (Update never writes it); the record returned says so too.
		p.UpdateSource, p.UpdateSourceID, p.AutoUpdate, p.UpdateState = existing.UpdateSource, existing.UpdateSourceID, existing.AutoUpdate, existing.UpdateState
	}
	return p, nil
}

// extractPluginToStaging computes the plugin's canonical dir and, on
// upgrade, a sibling staging dir, then extracts the zip into it. On upgrade
// the extraction lands in the staging dir so a failed upgrade never touches
// the live version; on a fresh install the staging dir IS the final dir
// (nothing to protect). Sets p.InstallDir on success.
func (s *InstallerService) extractPluginToStaging(p *plugin.Plugin, existing *plugin.Plugin, zipPath string) (finalDir, stagingDir string, err error) {
	finalDir = filepath.Join(s.pluginDir, p.ID)
	stagingDir = finalDir
	if existing != nil {
		stagingDir = finalDir + ".upgrade"
	}
	if s.installer != nil {
		// Clear any leftover staging dir from a previously-interrupted upgrade.
		// Leftovers that could not be cleared would be installed with the zip,
		// unread by an analysis kept from its preview: the upgrade stops here.
		if stagingDir != finalDir && s.fs != nil {
			if rmErr := s.fs.RemoveAll(stagingDir); rmErr != nil {
				return finalDir, stagingDir, fmt.Errorf("clear leftover upgrade dir: %w", rmErr)
			}
		}
		if err := s.installer.Extract(zipPath, stagingDir); err != nil {
			return finalDir, stagingDir, fmt.Errorf("extract plugin: %w", err)
		}
		p.InstallDir = stagingDir
	}
	return finalDir, stagingDir, nil
}

// validateStagedPlugin runs every check that operates on the extracted
// staging dir: theme.css sanitization, theme.js forbidden-pattern scanning,
// SDK stub copy, ownership fixup, and static security analysis.
func (s *InstallerService) validateStagedPlugin(ctx context.Context, p *plugin.Plugin) error {
	if p.InstallDir != "" && p.IsTheme() && s.cssSanitizer != nil {
		themePath := filepath.Join(p.InstallDir, "theme.css")
		raw, readErr := os.ReadFile(themePath)
		// A present-but-unreadable theme.css must NOT skip sanitization (that
		// would serve it raw); only a genuinely-absent file is fine to skip.
		if readErr != nil && !os.IsNotExist(readErr) {
			return fmt.Errorf("read theme.css for sanitization: %w", readErr)
		}
		if readErr == nil {
			sanitized, warns := s.cssSanitizer.SanitizeCSS(raw)
			if len(warns) > 0 {
				slog.WarnContext(ctx, "css sanitizer cleaned theme at install", slog.String("pluginID", p.ID), slog.Any("warnings", warns))
				// The write-back is the only sanitization barrier - theme_asset
				// serves theme.css raw (and pre-auth on the login page). If it
				// fails, fail the install so the deferred cleanup removes the dir
				// rather than leaving the dangerous original on disk.
				if writeErr := os.WriteFile(themePath, sanitized, 0o644); writeErr != nil { //nolint:gosec // G703 FP: themePath = pluginDir/<plugin-id>/theme.css, both components server-controlled, filename is a literal - no user-tainted path element
					return fmt.Errorf("persist sanitized theme.css: %w", writeErr)
				}
			}
		}
	}

	if p.InstallDir != "" && p.IsTheme() {
		jsPath := filepath.Join(p.InstallDir, "theme.js")
		raw, readErr := os.ReadFile(jsPath)
		// A present-but-unreadable theme.js must NOT skip the scan (that would
		// serve forbidden JS to clients); only a genuinely-absent file is fine.
		if readErr != nil && !os.IsNotExist(readErr) {
			return fmt.Errorf("read theme.js for scanning: %w", readErr)
		}
		if readErr == nil {
			scanErr, scanWarns := themejs.Scan(raw)
			if len(scanWarns) > 0 {
				slog.WarnContext(ctx, "theme JS scanner warnings", slog.String("pluginID", p.ID), slog.Any("warnings", scanWarns))
			}
			if scanErr != nil {
				return fmt.Errorf("plugin blocked: theme.js contains forbidden pattern: %w", scanErr)
			}
		}
	}

	if p.InstallDir != "" && s.fs != nil {
		if cpErr := s.fs.CopySDKStubs(p.Language, p.InstallDir); cpErr != nil {
			slog.WarnContext(ctx, "copy SDK stubs", slog.String("pluginID", p.ID), slog.Any("err", cpErr))
		}
	}

	if p.InstallDir != "" && os.Getuid() == 0 && s.fs != nil {
		s.fs.ChownPluginDir(p.InstallDir)
	}

	if s.analyzer != nil && p.InstallDir != "" {
		// The verdict the preview (or the automatic update's check) reached on
		// this very zip stands: same bytes, same rules. Not for a theme, whose
		// theme.css was just rewritten: its files are read as they will be served.
		var report *plugin.AnalysisReport
		if !p.IsTheme() {
			report = s.recalledAnalysis(p.SourceHash, p.WebRoot)
		}
		var analyzeErr error
		if report == nil {
			report, analyzeErr = s.analyzer.Analyze(p.InstallDir, p.WebRoot)
		}
		if analyzeErr != nil {
			// Fail-closed: without a clean analysis we cannot grant install -
			// a third-party plugin could ship obfuscated malware that the
			// regex analyzer choked on and we'd otherwise install it blind.
			slog.ErrorContext(ctx, "plugin static analysis failed", slog.String("pluginID", p.ID), slog.Any("err", analyzeErr))
			return fmt.Errorf("plugin blocked: static analysis failed: %w", analyzeErr)
		}
		if !report.Safe {
			return &PluginBlockedError{Issues: report.Issues, Categories: report.Categories}
		}
		// Escalate specific WARNING categories to blocking. These patterns are
		// dangerous enough that admin opt-in (like native-binary) or a source
		// fix is required before install. Categories not listed here remain
		// non-blocking warnings persisted for admin review post-install.
		if err := s.checkEscalatedWarnings(ctx, p, report); err != nil {
			return err
		}
		// Native binaries and archives bypass the static analyzer (they
		// are opaque blobs). Block installation by default - the manifest
		// must explicitly request the `native-binary` permission so the
		// admin sees and accepts the elevated risk at preview time.
		if !slices.Contains(p.Permissions, nativeBinaryPerm) {
			if report.HasCategory("compiled_binary") || report.HasCategory("embedded_archive") {
				return fmt.Errorf("plugin blocked: bundles compiled binaries or archives - declare permission %q in manifest to opt in", nativeBinaryPerm)
			}
		}
		// hardware.gpu is the highest-risk permission - append a loud, specific
		// CRITICAL warning so the admin sees it at preview alongside the analyzer
		// findings and consents to the GPU residual risk deliberately.
		if slices.Contains(p.Permissions, gpuPermission) {
			report.Issues = append(report.Issues, gpuPermissionWarning)
			slog.WarnContext(ctx, "plugin declares hardware.gpu (highest-risk permission - render node grant)",
				slog.String("pluginID", p.ID))
		}
		// Persist non-blocking warnings so the admin can audit them
		// post-install (compiled binaries, symlinks, base64 blobs,
		// suspicious URLs). UI exposes these on plugin detail.
		p.AnalysisReport = report
	}
	return nil
}

// swapAndPersistPlugin promotes a validated staging dir over the live
// version on upgrade, then persists the plugin row (Update in place on
// upgrade to keep the FK-referenced id stable and avoid cascade-deleting
// plugin_data, or Create for a fresh install). On upgrade the previous version
// stays on disk as <dir>.old until the row is written: a failed write renames
// it back, so files and row never describe different versions. The returned
// swapped is true once finalDir holds files the caller's deferred cleanup must
// not touch - the new version, or the old one restored by a rollback.
func (s *InstallerService) swapAndPersistPlugin(ctx context.Context, p *plugin.Plugin, existing *plugin.Plugin, stagingDir, finalDir string) (swapped bool, err error) {
	if existing == nil {
		if err = s.plugins.Create(ctx, p); err != nil {
			return false, fmt.Errorf("InstallerService.InstallPlugin: %w", err)
		}
		return false, nil
	}

	// A LAN grant was given to the code the admin saw, with the permissions it
	// asked for then: a new permission set drops it, before the new version
	// can run. Failing to drop it aborts the upgrade (fail closed).
	if s.lanGrants != nil {
		reason := fmt.Sprintf("permissions changed by the update from %s to %s", existing.Version, p.Version)
		if _, rerr := s.lanGrants.RevokeOnPermissionChange(ctx, existing.ID, existing.Permissions, p.Permissions, reason); rerr != nil {
			return false, fmt.Errorf("revoke LAN destination before upgrade: %w", rerr)
		}
	}

	// All validation on the staging dir passed: swap it over the live version.
	// Any failure before this point left the live version fully intact - files,
	// DB row and config all untouched.
	backupDir, err := s.swapUpgradeIntoPlace(ctx, existing, stagingDir, finalDir)
	if err != nil {
		return false, fmt.Errorf("in-place upgrade: %w", err)
	}
	p.InstallDir = finalDir

	if err = s.plugins.Update(ctx, p); err != nil {
		s.restoreLiveDir(ctx, existing.ID, finalDir, backupDir)
		return true, fmt.Errorf("InstallerService.InstallPlugin: %w", err)
	}
	s.discardBackup(ctx, existing.ID, backupDir)
	return true, nil
}

// swapUpgradeIntoPlace promotes a validated, staged upgrade over the live
// version: it stops the old runner, drops cached permissions, renames the live
// dir aside to <finalDir>.old and renames the staging dir into finalDir. Both
// steps are renames within the plugin dir, so the live version is never
// half-deleted: if the second rename fails the first is undone. It returns the
// backup dir, which the caller drops once the row is written or renames back
// if that write fails. It deliberately leaves the DB row (and its plugin_data,
// which FK-cascades on plugins.id ON DELETE) intact - the caller reuses the same
// id and Updates the row, so config survives.
func (s *InstallerService) swapUpgradeIntoPlace(ctx context.Context, existing *plugin.Plugin, stagingDir, finalDir string) (backupDir string, err error) {
	if existing.Status == plugin.Running {
		stopCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		stopErr := s.runner.Stop(stopCtx, existing.ID)
		cancel()
		if stopErr != nil {
			slog.WarnContext(ctx, "stop old plugin before upgrade failed, killing",
				slog.String("pluginID", existing.ID), slog.Any("err", stopErr))
			if killErr := s.runner.Kill(existing.ID); killErr != nil {
				slog.WarnContext(ctx, "kill old plugin before upgrade failed",
					slog.String("pluginID", existing.ID), slog.Any("err", killErr))
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	if s.permChecker != nil {
		s.permChecker.InvalidatePermissions(existing.ID)
	}
	if s.fs == nil {
		return "", nil
	}
	backupDir = finalDir + upgradeBackupSuffix
	// A leftover from an earlier interrupted upgrade would make the rename fail.
	s.fs.RemoveAll(backupDir) //nolint:errcheck
	// Move the live dir aside, retrying the transient busy-file window (bwrap
	// unmount), then rename staging into place.
	mvErr := s.fs.Rename(finalDir, backupDir)
	for i := 0; mvErr != nil && !errors.Is(mvErr, os.ErrNotExist) && i < len(uninstallRetryDelays); i++ {
		time.Sleep(uninstallRetryDelays[i])
		mvErr = s.fs.Rename(finalDir, backupDir)
	}
	switch {
	case errors.Is(mvErr, os.ErrNotExist):
		// The live dir is already gone (a data volume restored without its
		// plugin files): nothing to keep, and this upgrade is what repairs
		// the plugin. No backup, so no rollback rename either.
		slog.WarnContext(ctx, "plugin dir missing before upgrade, installing the new version in its place",
			slog.String("pluginID", existing.ID), slog.String("dir", finalDir))
		backupDir = ""
	case mvErr != nil:
		return "", fmt.Errorf("move old plugin dir aside: %w", mvErr)
	}
	if err := s.fs.Rename(stagingDir, finalDir); err != nil {
		if backupDir == "" {
			return "", fmt.Errorf("move upgraded plugin into place: %w", err)
		}
		if rbErr := s.fs.Rename(backupDir, finalDir); rbErr != nil {
			slog.ErrorContext(ctx, "restore old plugin dir after failed swap",
				slog.String("pluginID", existing.ID), slog.String("backup", backupDir), slog.Any("err", rbErr))
		}
		return "", fmt.Errorf("swap upgraded plugin into place: %w", err)
	}
	return backupDir, nil
}

// restoreLiveDir puts the previous version back after the swap succeeded but
// the row could not be written.
func (s *InstallerService) restoreLiveDir(ctx context.Context, pluginID, finalDir, backupDir string) {
	if s.fs == nil || backupDir == "" {
		return
	}
	if err := s.fs.RemoveAll(finalDir); err != nil {
		slog.ErrorContext(ctx, "remove new plugin dir for rollback",
			slog.String("pluginID", pluginID), slog.Any("err", err))
		return
	}
	if err := s.fs.Rename(backupDir, finalDir); err != nil {
		slog.ErrorContext(ctx, "restore old plugin dir after failed persist",
			slog.String("pluginID", pluginID), slog.String("backup", backupDir), slog.Any("err", err))
	}
}

// discardBackup drops the previous version once the upgrade is persisted. A
// failure only leaves a dir behind for the next upgrade or the boot sweep.
func (s *InstallerService) discardBackup(ctx context.Context, pluginID, backupDir string) {
	if s.fs == nil || backupDir == "" {
		return
	}
	if err := s.fs.RemoveAll(backupDir); err != nil {
		slog.WarnContext(ctx, "remove previous plugin version",
			slog.String("pluginID", pluginID), slog.String("dir", backupDir), slog.Any("err", err))
	}
}

// startPluginAndUpdateStatus starts the runner (non-theme, enabled plugins
// only) and persists the resulting status. It returns true when starting
// failed - the plugin is still considered successfully installed (status
// Error, not a rollback) and the caller must return early, skipping the
// "installed" event publish.
func (s *InstallerService) startPluginAndUpdateStatus(ctx context.Context, p *plugin.Plugin) (startFailed bool) {
	switch {
	case !p.IsTheme() && p.Enabled:
		if err := s.runner.Start(ctx, p); err != nil {
			p.Status = plugin.Error
			p.ErrorMessage = err.Error()
			if updateErr := s.plugins.Update(ctx, p); updateErr != nil {
				slog.WarnContext(ctx, "update plugin status failed", slog.String("pluginID", p.ID), slog.Any("err", updateErr))
			}
			return true
		}
		if s.permChecker != nil {
			s.permChecker.LoadPermissions(p.ID, p.Permissions)
		}
		p.Status = plugin.Initializing
	case !p.IsTheme():
		// Upgrading a plugin the admin had disabled: keep it stopped rather than
		// silently re-starting it on update.
		p.Status = plugin.Stopped
	default:
		p.Status = plugin.Running
	}
	if err := s.plugins.Update(ctx, p); err != nil {
		slog.WarnContext(ctx, "update plugin status failed", slog.String("pluginID", p.ID), slog.Any("err", err))
	}
	return false
}

// checkEscalatedWarnings blocks installation when the analysis report contains
// WARNING-severity findings in categories whose risk is high enough to require
// either a source fix or explicit opt-in, not just post-install admin review.
//
// Escalated categories:
//   - "deserialization": yaml.load without Loader - replace with yaml.safe_load
//   - "obfuscation" (warning-level patterns): str_rot13, chr() chains - code obfuscation
//   - "native_code" (Go unsafe.*): allowed when the "native-binary" permission is declared
func (s *InstallerService) checkEscalatedWarnings(_ context.Context, p *plugin.Plugin, report *plugin.AnalysisReport) error {
	blockAndClean := func(msg string) error {
		if s.fs != nil {
			s.fs.RemoveAll(p.InstallDir) //nolint:errcheck
		}
		return fmt.Errorf("plugin blocked: %s", msg)
	}

	if msg := blockingWarning(report, p.Permissions); msg != "" {
		return blockAndClean(msg)
	}
	return nil
}

// blockingWarning names the warning categories that refuse a package although
// they are not critical; empty when there is none. The install and the
// automatic update judge a package by this same rule.
func blockingWarning(report *plugin.AnalysisReport, permissions []string) string {
	if report.HasWarningCategory("deserialization") {
		return "unsafe deserialization patterns detected (e.g. yaml.load without Loader) - use safe alternatives such as yaml.safe_load()"
	}
	if report.HasWarningCategory("obfuscation") {
		return "code obfuscation patterns detected (str_rot13, chr() concatenation) - remove obfuscated constructs before installing"
	}
	// native_code warnings (Go unsafe.*) require explicit native-binary opt-in
	// because unsafe code bypasses Go memory safety guarantees.
	if report.HasWarningCategory("native_code") && !slices.Contains(permissions, nativeBinaryPerm) {
		return fmt.Sprintf("native/unsafe code patterns detected - declare permission %q in manifest to opt in", nativeBinaryPerm)
	}
	return ""
}
