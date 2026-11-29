package plugin

import (
	"context"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/ssrf"
)

// installer_service.go holds the InstallerService type, its wiring (options +
// constructor) and the default filesystem lister. The behaviour lives in
// cohesive sibling files:
//   - install.go   the install/upgrade write pipeline + static analysis
//   - preview.go   read-only manifest/diff previews
//   - update.go    apply-update + permission-escalation guard
//   - uninstall.go removal + orphan-dir cleanup
//   - semver.go    hashing / semver / set helpers

type InstallerService struct {
	plugins      plugin.PluginRepository
	runner       plugin.PluginRunner
	parser       plugin.ManifestParser
	events       shared.EventBus
	installer    plugin.PluginInstaller
	analyzer     plugin.PluginAnalyzer
	sigVerifier  plugin.SignatureVerifier
	publishers   *TrustedPublisherService
	runtimes     plugin.RuntimeAvailabilityChecker
	fs           plugin.PluginFileSystem
	cssSanitizer plugin.CSSSanitizer
	permChecker  *PermissionChecker
	pluginDir    string
	installMu    sync.Mutex
	// httpClient downloads remote plugin ZIPs. Defaults to the ssrf-safe
	// client with no proxy: the link is the admin's input, and through a
	// proxy the dialer would only see the proxy, never the real target.
	// Tests inject their own via InstallerWithHTTPClient to reach loopback.
	httpClient *http.Client
	// listDirsFn lists names of plg-* subdirectories under a base dir.
	// Defaults to an os.ReadDir-based implementation; injectable for tests.
	listDirsFn func(baseDir string) ([]string, error)
	// serverVersion is checked against a manifest's min_evey_version; empty
	// (or a dev build) skips the check.
	serverVersion string
	// releases resolves a repository link to its latest release; nil leaves
	// repository links unsupported.
	releases plugin.ReleaseSource
	// analyses keeps the last static analysis reports by zip hash, see
	// analysis_memo.go.
	analyses *analysisMemo
	// lanGrants drops a plugin's LAN grant when an update changes its
	// permissions; nil when no grant can exist.
	lanGrants LanGrantRevoker
	// box seals the config fields an update makes secret; nil stores them as is.
	box shared.SecretBox
}

// InstallerWithSecretBox seals, at update time, the kept config values whose
// field the new version marks secret.
func InstallerWithSecretBox(box shared.SecretBox) InstallerOption {
	return func(s *InstallerService) { s.box = box }
}

// LanGrantRevoker drops a LAN grant whose plugin changed permissions
// (*LanDestinationService).
type LanGrantRevoker interface {
	RevokeOnPermissionChange(ctx context.Context, pluginID string, oldPerms, newPerms []string, reason string) (bool, error)
}

// InstallerWithLanGrantRevoker wires the LAN grant revocation of an update.
func InstallerWithLanGrantRevoker(r LanGrantRevoker) InstallerOption {
	return func(s *InstallerService) { s.lanGrants = r }
}

// WithLanGrantRevoker wires the revocation after construction, for a wiring
// that builds the LAN service later. Call it before any install runs.
func (s *InstallerService) WithLanGrantRevoker(r LanGrantRevoker) *InstallerService {
	s.lanGrants = r
	return s
}

// InstallerWithServerVersion sets the running server's version, which a
// manifest's min_evey_version must not exceed.
func InstallerWithServerVersion(v string) InstallerOption {
	return func(s *InstallerService) { s.serverVersion = v }
}

type InstallerOption func(*InstallerService)

func InstallerWithInstaller(installer plugin.PluginInstaller) InstallerOption {
	return func(s *InstallerService) { s.installer = installer }
}

func InstallerWithAnalyzer(analyzer plugin.PluginAnalyzer) InstallerOption {
	return func(s *InstallerService) { s.analyzer = analyzer }
}

func InstallerWithPermissionChecker(pc *PermissionChecker) InstallerOption {
	return func(s *InstallerService) { s.permChecker = pc }
}

func InstallerWithPluginDir(dir string) InstallerOption {
	return func(s *InstallerService) { s.pluginDir = dir }
}

func InstallerWithFileSystem(fs plugin.PluginFileSystem) InstallerOption {
	return func(s *InstallerService) { s.fs = fs }
}

func InstallerWithCSSSanitizer(cs plugin.CSSSanitizer) InstallerOption {
	return func(s *InstallerService) { s.cssSanitizer = cs }
}

func InstallerWithSignatureVerifier(v plugin.SignatureVerifier) InstallerOption {
	return func(s *InstallerService) { s.sigVerifier = v }
}

// InstallerWithTrustedPublishers wires the trusted-publisher keyring the admin
// RPCs manage. Without it those RPCs report the feature as unavailable.
func InstallerWithTrustedPublishers(tp *TrustedPublisherService) InstallerOption {
	return func(s *InstallerService) { s.publishers = tp }
}

// Publishers returns the trusted-publisher service, nil when not wired.
func (s *InstallerService) Publishers() *TrustedPublisherService { return s.publishers }

// InstallerWithRuntimeChecker wires a host-runtime detector. When set, the
// installer refuses any plugin whose declared language is not available
// on the host, with an actionable message naming the supported runtimes.
// When unset (nil), the check is skipped (preserves existing behaviour for
// tests + callers that opt out).
func InstallerWithRuntimeChecker(c plugin.RuntimeAvailabilityChecker) InstallerOption {
	return func(s *InstallerService) { s.runtimes = c }
}

// InstallerWithHTTPClient replaces the default ssrf-safe HTTP client used
// to fetch remote plugin ZIPs. Intended for tests that need to download
// from a loopback httptest server - production should not bypass SSRF.
func InstallerWithHTTPClient(c *http.Client) InstallerOption {
	return func(s *InstallerService) { s.httpClient = c }
}

// InstallerWithReleaseSource lets an install source be a repository link,
// resolved to its latest release, and lets an installed plugin follow it.
func InstallerWithReleaseSource(r plugin.ReleaseSource) InstallerOption {
	return func(s *InstallerService) { s.releases = r }
}

// defaultListDirs is the production implementation of listDirsFn - backed
// by os.ReadDir, returns only the names of subdirectories.
func defaultListDirs(baseDir string) ([]string, error) {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func NewInstallerService(
	plugins plugin.PluginRepository,
	runner plugin.PluginRunner,
	parser plugin.ManifestParser,
	events shared.EventBus,
	opts ...InstallerOption,
) *InstallerService {
	s := &InstallerService{
		plugins:   plugins,
		runner:    runner,
		parser:    parser,
		events:    events,
		pluginDir: defaultPluginBaseDir,
		analyses:  newAnalysisMemo(),
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.httpClient == nil {
		s.httpClient = ssrf.SafeHTTPClientNoProxy(5 * time.Minute)
	}
	return s
}
