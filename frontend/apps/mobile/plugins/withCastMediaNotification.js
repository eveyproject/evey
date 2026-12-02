const { withAndroidManifest, withMainApplication } = require("expo/config-plugins");

// The Cast SDK references MediaNotificationService (it carries the media
// notification, hence the foreground service that keeps Android from freezing
// the sender) but declares it in NONE of its AARs: checked on
// play-services-cast-framework 22.3.1, whose manifest only holds
// MediaIntentReceiver and ReconnectionService. Without an app-side
// declaration, the service cannot start, the app is frozen as soon as it goes
// to the background, and the receiver ends up torn down by the box for lack
// of a sender. Since targetSdk 34 the mediaPlayback type and its permission
// are required.
const SERVICE = "com.google.android.gms.cast.framework.media.MediaNotificationService";
const PERMISSION = "android.permission.FOREGROUND_SERVICE_MEDIA_PLAYBACK";
// Locks held by cast/CastKeepAlive.kt during a Cast session: the foreground
// service stops the process from being frozen, not the CPU from suspending
// with the screen off - without a wakelock the CASTV2 heartbeat PONGs stop and
// the box tears down the receiver.
const KEEPALIVE_PERMISSIONS = [
  "android.permission.WAKE_LOCK",
  "android.permission.ACCESS_WIFI_STATE",
];

// The expanded controller activity: GoogleCastOptionsProvider calls
// setExpandedControllerActivityClassName() unconditionally, while the
// package's plugin only declares it if passed expandedController: true. The
// SDK's media notification therefore targeted a component missing from the
// manifest.
const EXPANDED_CONTROLLER = "com.reactnative.googlecast.RNGCExpandedControllerActivity";

// The Cast session CPU/Wi-Fi lock lives natively (cast/CastKeepAlive.kt) and
// must be hooked in at application startup. A prebuild --clean would
// regenerate MainApplication.kt without this line, and the failure would come
// back silently: this plugin re-injects it.
const INSTALL_LINE = "CastKeepAlive.install(this)";
const INSTALL_IMPORT = "import com.evey.app.cast.CastKeepAlive";

function withCastKeepAliveInstall(config) {
  return withMainApplication(config, (cfg) => {
    let src = cfg.modResults.contents;
    if (!src.includes(INSTALL_IMPORT)) {
      src = src.replace(/^(package .+)$/m, `$1\n\n${INSTALL_IMPORT}`);
    }
    if (!src.includes(INSTALL_LINE)) {
      src = src.replace(/(loadReactNative\(this\))/, `$1\n    ${INSTALL_LINE}`);
    }
    cfg.modResults.contents = src;
    return cfg;
  });
}

module.exports = function withCastMediaNotification(config) {
  config = withCastKeepAliveInstall(config);
  return withAndroidManifest(config, (cfg) => {
    const manifest = cfg.modResults.manifest;
    manifest["uses-permission"] = manifest["uses-permission"] ?? [];
    for (const perm of [PERMISSION, ...KEEPALIVE_PERMISSIONS]) {
      const has = manifest["uses-permission"].some((p) => p.$?.["android:name"] === perm);
      if (!has) manifest["uses-permission"].push({ $: { "android:name": perm } });
    }

    const app = manifest.application?.[0];
    if (!app) return cfg;
    app.activity = app.activity ?? [];
    if (!app.activity.some((a) => a.$?.["android:name"] === EXPANDED_CONTROLLER)) {
      app.activity.push({ $: { "android:name": EXPANDED_CONTROLLER, "android:exported": "false" } });
    }
    app.service = app.service ?? [];
    const declared = app.service.some((s) => s.$?.["android:name"] === SERVICE);
    if (!declared) {
      app.service.push({
        $: {
          "android:name": SERVICE,
          "android:exported": "false",
          "android:foregroundServiceType": "mediaPlayback",
        },
      });
    }
    return cfg;
  });
};
