const { withAndroidManifest } = require("expo/config-plugins");

// The TV ships @evey/offline-audio for its ac3go decoder (the player decodes
// AC-3/E-AC-3 when the HDMI output does not take Dolby as-is), but NOT the
// download audio conversion, which only exists on the phone. The module's
// manifest declares the foreground service of that conversion (type
// dataSync) and its permission: keeping them on the TV would require a
// foreground service declaration in the Play Console for a feature that is
// absent. This plugin removes them at merge time.
//
// FOREGROUND_SERVICE and WAKE_LOCK stay: playback (expo-video's media
// service) needs them, removing them would break something else.
const SERVICE = "com.evey.offlineaudio.OfflineAudioService";
const DATA_SYNC = "android.permission.FOREGROUND_SERVICE_DATA_SYNC";

function markRemoved(list, name) {
  const existing = list.find((e) => e.$?.["android:name"] === name);
  if (existing) {
    existing.$["tools:node"] = "remove";
    return;
  }
  list.push({ $: { "android:name": name, "tools:node": "remove" } });
}

function withoutOfflineAudioService(config) {
  return withAndroidManifest(config, (cfg) => {
    const manifest = cfg.modResults.manifest;
    manifest.$ = manifest.$ ?? {};
    // Same guard as withNoAdId: without this namespace, tools:node is ignored.
    manifest.$["xmlns:tools"] = manifest.$["xmlns:tools"] ?? "http://schemas.android.com/tools";

    manifest["uses-permission"] = manifest["uses-permission"] ?? [];
    markRemoved(manifest["uses-permission"], DATA_SYNC);

    const app = manifest.application?.[0];
    if (app) {
      app.service = app.service ?? [];
      markRemoved(app.service, SERVICE);
    }
    return cfg;
  });
}

module.exports = withoutOfflineAudioService;
