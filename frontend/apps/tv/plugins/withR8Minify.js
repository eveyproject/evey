const { withGradleProperties, withDangerousMod } = require("expo/config-plugins");
const fs = require("node:fs");
const path = require("node:path");

// R8 on the TV, as on the phone (android.enableMinifyInReleaseBuilds in
// apps/mobile/android/gradle.properties, which is tracked by git; the TV's is
// a prebuild artifact, ignored, so the setting lives here).
//
// Why: the TV AAB had neither r8.json nor a mapping, hence the Play Console
// warning "no deobfuscation file" (measured: mobile ships proguard.map, the TV
// does not), and 4 dex files of ~30 MB.
//
// The rules are only those that an ACTIVE build already asked of mobile
// (apps/mobile/android/app/proguard-rules.pro) and that also concern the TV:
// the TV ships expo-secure-store and the offline-audio module (its own rules,
// consumer-rules.pro, keep go.** and com.evey.offlineaudio.**: the gomobile
// JNI bridge and the ac3go player built by reflection).
const MARK = "# --- evey: R8 rules (withR8Minify) ---";
const RULES = `${MARK}
# expo Record conversion finds these via kotlin-reflect; R8 -optimize strips their
# kotlin.Metadata unless kept (SecureStoreOptions cast NPE at boot, expo/expo#28010).
# expo-secure-store holds the TV's session and settings.
-keep @interface expo.modules.kotlin.records.Field { *; }
-keep @interface expo.modules.kotlin.records.Required { *; }
-keep class com.facebook.react.turbomodule.** { *; }
`;

function setProperty(props, key, value) {
  const existing = props.find((p) => p.type === "property" && p.key === key);
  if (existing) existing.value = value;
  else props.push({ type: "property", key, value });
}

function withR8Minify(config) {
  config = withGradleProperties(config, (cfg) => {
    setProperty(cfg.modResults, "android.enableMinifyInReleaseBuilds", "true");
    setProperty(cfg.modResults, "android.enableShrinkResourcesInReleaseBuilds", "true");
    return cfg;
  });
  return withDangerousMod(config, [
    "android",
    async (cfg) => {
      const file = path.join(cfg.modRequest.platformProjectRoot, "app", "proguard-rules.pro");
      const current = fs.existsSync(file) ? fs.readFileSync(file, "utf8") : "";
      if (!current.includes(MARK)) fs.writeFileSync(file, `${current.replace(/\n*$/, "\n")}\n${RULES}`);
      return cfg;
    },
  ]);
}

module.exports = withR8Minify;
module.exports.MARK = MARK;
