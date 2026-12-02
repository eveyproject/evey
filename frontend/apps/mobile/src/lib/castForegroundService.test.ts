import { describe, it, expect } from "vitest";
import { readFileSync } from "fs";
import { resolve } from "path";

// The Cast SDK's foreground service is declared by NO Google AAR (checked on
// play-services-cast-framework 22.3.1: its manifest only holds
// MediaIntentReceiver and ReconnectionService). The app must declare it, with
// its foregroundServiceType, or Android refuses to start it and the Cast media
// notification never exists - the app is then frozen as soon as it goes to the
// background, the sender dies, and the receiver ends up torn down by the box
// (ReportProgress stops dead shortly after the cast starts, then resumes on
// reactivation). An earlier beta added POST_NOTIFICATIONS for a service that
// was not there.
const MANIFEST = resolve(__dirname, "../../android/app/src/main/AndroidManifest.xml");

describe("AndroidManifest - Cast foreground service", () => {
  const xml = readFileSync(MANIFEST, "utf8");

  it("declare MediaNotificationService", () => {
    expect(xml).toContain("com.google.android.gms.cast.framework.media.MediaNotificationService");
  });

  it("mediaPlayback type on this service (mandatory from targetSdk 34)", () => {
    const svc = xml.match(/<service[^>]*MediaNotificationService[^>]*\/>/s)?.[0] ?? "";
    expect(svc).toContain('android:foregroundServiceType="mediaPlayback"');
    expect(svc).toContain('android:exported="false"');
  });

  it("requests the FOREGROUND_SERVICE_MEDIA_PLAYBACK permission", () => {
    expect(xml).toContain("android.permission.FOREGROUND_SERVICE_MEDIA_PLAYBACK");
  });

  it("keeps POST_NOTIFICATIONS, without which the notification stays invisible", () => {
    expect(xml).toContain("android.permission.POST_NOTIFICATIONS");
  });

  it("declares the expanded controller activity that the SDK references unconditionally", () => {
    // GoogleCastOptionsProvider appelle setExpandedControllerActivityClassName()
    // unconditionally: without this declaration the SDK's notification stack
    // targets a component missing from the manifest.
    expect(xml).toContain("com.reactnative.googlecast.RNGCExpandedControllerActivity");
  });
});

// The CPU lock is the piece that was missing: a foreground service stops
// Android from FREEZING the process, but it does not stop the CPU from
// suspending with the screen off. Without a wakelock the CASTV2 heartbeat
// PONGs stop, the box closes the sender socket then tears down the receiver -
// measured in prod: the TV died a few minutes after the phone went silent. A
// very common Android Cast client holds exactly this lock; RNGC 4.9.1 holds
// none.
describe("Cast session CPU/Wi-Fi lock", () => {
  const xml = readFileSync(MANIFEST, "utf8");
  const mainApp = readFileSync(
    resolve(__dirname, "../../android/app/src/main/java/com/evey/app/MainApplication.kt"),
    "utf8",
  );
  const keepAlive = readFileSync(
    resolve(__dirname, "../../android/app/src/main/java/com/evey/app/cast/CastKeepAlive.kt"),
    "utf8",
  );

  it("requests WAKE_LOCK and ACCESS_WIFI_STATE", () => {
    expect(xml).toContain("android.permission.WAKE_LOCK");
    expect(xml).toContain("android.permission.ACCESS_WIFI_STATE");
  });

  it("is hooked in at application startup", () => {
    expect(mainApp).toContain("import com.evey.app.cast.CastKeepAlive");
    expect(mainApp).toContain("CastKeepAlive.install(this)");
  });

  it("follows the Cast session, without going through the JS that dies with the screen", () => {
    expect(keepAlive).toContain("SessionManagerListener<CastSession>");
    expect(keepAlive).toContain("addSessionManagerListener");
    expect(keepAlive).toContain("PARTIAL_WAKE_LOCK");
    // Acquired on start AND on session resume, released on all three ways it
    // can end: a finished session must not leave the CPU held, nor must a
    // failed start.
    expect(keepAlive).toContain("onSessionStarted");
    expect(keepAlive).toContain("onSessionResumed");
    expect(keepAlive).toContain("onSessionEnded");
    expect(keepAlive).toContain("onSessionStartFailed");
    expect(keepAlive).toContain("onSessionResumeFailed");
  });

  it("does NOT use the Wi-Fi LOW_LATENCY mode, inactive with the screen off", () => {
    // WIFI_MODE_FULL_LOW_LATENCY is only active when the app is in the
    // foreground AND the screen is on: it would do nothing in the one case
    // being fixed.
    expect(keepAlive).not.toContain("WIFI_MODE_FULL_LOW_LATENCY");
    expect(keepAlive).toContain("WIFI_MODE_FULL_HIGH_PERF");
  });
});
