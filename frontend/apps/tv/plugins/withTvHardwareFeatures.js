const { withAndroidManifest } = require("expo/config-plugins");

// Play counts compatible devices from the features the manifest REQUIRES -
// including those a permission implies without anyone having written them. A
// release was served to only 12 Android TV devices: expo-audio declares
// RECORD_AUDIO, which Play translates into "microphone required", and most
// televisions do not declare one. The TV app only PLAYS audio
// (TVMusicPlayer), it never records: the permission goes, and the features a
// television may lack are declared optional, as the Android TV docs ask
// (touchscreen, faketouch, microphone, camera, location, sensors,
// screen.portrait). leanback, for its part, stays REQUIRED (config-tv,
// androidTVRequired).
//
// The same removals for what the TV NEVER does (checked in the code and in the
// manifest merge report):
//   SYSTEM_ALERT_WINDOW: added by the prebuild-generated manifest, no code
//     draws over another app ("Overlay" in the source = React components, not
//     a system window); Play looks askance at this permission.
//   READ/WRITE_EXTERNAL_STORAGE: added by the prebuild, expo-image and
//     expo-file-system; the TV only writes to cacheDirectory (plugin bundle
//     cache, packages/client/src/native/pluginBundleCache.ts), never to
//     shared storage - downloads only exist on the phone (media-caps
//     getPublicDownloadsDir, apps/mobile only).
//   USE_BIOMETRIC / USE_FINGERPRINT: come from androidx.biometric, pulled in
//     by expo-secure-store; the TV never calls it with requireAuthentication.
// FOREGROUND_SERVICE and WAKE_LOCK STAY (expo-video's media service, see
// withoutOfflineAudioService.js).
const REMOVED_PERMISSIONS = [
  "android.permission.RECORD_AUDIO",
  "android.permission.SYSTEM_ALERT_WINDOW",
  "android.permission.READ_EXTERNAL_STORAGE",
  "android.permission.WRITE_EXTERNAL_STORAGE",
  "android.permission.USE_BIOMETRIC",
  "android.permission.USE_FINGERPRINT",
];
const OPTIONAL_FEATURES = [
  "android.hardware.touchscreen",
  "android.hardware.faketouch",
  "android.hardware.microphone",
  "android.hardware.camera",
  "android.hardware.camera.any",
  "android.hardware.location",
  "android.hardware.location.gps",
  "android.hardware.location.network",
  "android.hardware.sensor.accelerometer",
  "android.hardware.sensor.gyroscope",
  "android.hardware.screen.portrait",
  "android.hardware.telephony",
  "android.hardware.wifi",
  "android.hardware.bluetooth",
  "android.hardware.nfc",
];

function withTvHardwareFeatures(config) {
  return withAndroidManifest(config, (cfg) => {
    const manifest = cfg.modResults.manifest;
    manifest.$ = manifest.$ ?? {};
    manifest.$["xmlns:tools"] = manifest.$["xmlns:tools"] ?? "http://schemas.android.com/tools";

    manifest["uses-permission"] = manifest["uses-permission"] ?? [];
    for (const name of REMOVED_PERMISSIONS) {
      const existing = manifest["uses-permission"].find((p) => p.$?.["android:name"] === name);
      if (existing) existing.$["tools:node"] = "remove";
      else manifest["uses-permission"].push({ $: { "android:name": name, "tools:node": "remove" } });
    }

    manifest["uses-feature"] = manifest["uses-feature"] ?? [];
    for (const name of OPTIONAL_FEATURES) {
      const existing = manifest["uses-feature"].find((f) => f.$?.["android:name"] === name);
      if (existing) existing.$["android:required"] = "false";
      else manifest["uses-feature"].push({ $: { "android:name": name, "android:required": "false" } });
    }
    return cfg;
  });
}

module.exports = withTvHardwareFeatures;
