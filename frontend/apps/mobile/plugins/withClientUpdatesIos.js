const { withExpoPlist, withXcodeProject } = require("expo/config-plugins");
const { execFileSync } = require("child_process");

// What the generated iOS project needs for the updates served by an instance
// (docs/client-updates.md), the counterpart of the Android manifest entries
// and Gradle block:
// - updates are verified through the certificate sent with them, against the
//   root the app carries;
// - stored updates are one set, whichever server address they came from
//   (expo-updates otherwise keeps one set per address);
// - launch bundles are never taken as binary patches;
// - the build records the release it is made from, the oldest served update
//   the app accepts (EveyReleaseFloor in the expo-updates patch). Prebuild
//   writes it and every Xcode build refreshes it, so a project generated at an
//   older commit does not keep an older floor.
// Expo's own config has no key for the first two settings.
const FLOOR_KEY = "EveyClientUpdateFloor";
const PHASE = "[Evey] Record the client update floor";
const PLIST = {
  EXUpdatesCodeSigningIncludeManifestResponseCertificateChain: true,
  EXUpdatesScopeKey: "evey",
  EXUpdatesEnableBsdiffPatchSupport: false,
};

function commitTime(projectRoot) {
  const seconds = execFileSync("git", ["log", "-1", "--format=%ct"], { cwd: projectRoot, encoding: "utf8" }).trim();
  if (!/^[0-9]+$/.test(seconds)) {
    throw new Error("client updates: git gave no commit time, the app would accept no update");
  }
  return `${seconds}000`;
}

const phaseScript = (projectName) => `set -e
floor=$(git -C "$PROJECT_DIR" log -1 --format=%ct 2>/dev/null || true)
case "$floor" in
  ''|*[!0-9]*) echo "error: client updates: git gave no commit time, the app would accept no update" >&2; exit 1 ;;
esac
plist="$PROJECT_DIR/${projectName}/Supporting/Expo.plist"
grep -q "<key>${FLOOR_KEY}</key>" "$plist" || { echo "error: client updates: ${FLOOR_KEY} is missing from Expo.plist" >&2; exit 1; }
perl -0pi -e 's#(<key>${FLOOR_KEY}</key>\\s*<string>)[^<]*#\${1}'"$floor"'000#' "$plist"
`;

function withClientUpdatesIos(config) {
  const withPlist = withExpoPlist(config, (cfg) => {
    Object.assign(cfg.modResults, PLIST, { [FLOOR_KEY]: commitTime(cfg.modRequest.projectRoot) });
    return cfg;
  });
  return withXcodeProject(withPlist, (cfg) => {
    const project = cfg.modResults;
    const target = project.getFirstTarget();
    const phases = target.firstTarget.buildPhases;
    if (phases.some((phase) => phase.comment === PHASE)) return cfg;
    project.addBuildPhase([], "PBXShellScriptBuildPhase", PHASE, target.uuid, {
      shellPath: "/bin/sh",
      shellScript: phaseScript(cfg.modRequest.projectName),
    });
    // Before the resources are copied into the app.
    phases.unshift(phases.pop());
    return cfg;
  });
}

module.exports = withClientUpdatesIos;
module.exports.FLOOR_KEY = FLOOR_KEY;
module.exports.PHASE = PHASE;
module.exports.PLIST = PLIST;
