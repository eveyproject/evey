const { withAndroidManifest } = require("expo/config-plugins");

// Evey uses NO advertising identifier, and must say so verifiably.
//
// Play requires an "advertising ID" declaration for any app that targets
// Android 13+ (the Play Console warning). The declaration is filled in the
// Console, but it must stay TRUE: the com.google.android.gms.permission.AD_ID
// permission is declared by several Google libraries
// (play-services-ads-identifier, and its transitive consumers) and the
// manifest merge then adds it without anyone asking. A dependency update
// would be enough to turn the declaration into a lie, and Play rejects for
// that.
//
// This plugin removes the permission at merge time. Checked: the merged
// manifest (debug and release) contained none, Cast Connect included - so
// this is a guard for the future, not a fix for a current gap. If the app
// ever MUST use the advertising ID, delete this plugin AND change the
// declaration in the Console, in that order.
const AD_ID = "com.google.android.gms.permission.AD_ID";

function withNoAdId(config) {
  return withAndroidManifest(config, (cfg) => {
    const manifest = cfg.modResults.manifest;
    manifest.$ = manifest.$ ?? {};
    // tools: is not declared by the template - without this namespace,
    // tools:node is silently ignored (and aapt refuses the build).
    manifest.$["xmlns:tools"] = manifest.$["xmlns:tools"] ?? "http://schemas.android.com/tools";

    manifest["uses-permission"] = manifest["uses-permission"] ?? [];
    const existing = manifest["uses-permission"].find((p) => p.$?.["android:name"] === AD_ID);
    if (existing) {
      existing.$["tools:node"] = "remove";
      return cfg;
    }
    manifest["uses-permission"].push({ $: { "android:name": AD_ID, "tools:node": "remove" } });
    return cfg;
  });
}

module.exports = withNoAdId;
