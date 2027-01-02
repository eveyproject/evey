import { useEffect, useRef, useState } from "react";
import { ActivityIndicator, View } from "react-native";
import { Redirect, Stack, router, usePathname } from "expo-router";
import { useAuthStore, useServerListStore } from "@evey/store";
import { useDeviceRegistration } from "../../src/hooks/useDeviceRegistration";
import { useProfileSettingsFollower } from "../../src/hooks/useProfileSettingsFollower";
import { useCastConnectReceiver } from "../../src/hooks/useCastConnectReceiver";
import { usePresenceHeartbeat } from "../../src/hooks/usePresenceHeartbeat";
import { TVMusicPlayer, TV_MUSIC_BAR_HEIGHT } from "../../src/components/TVMusicPlayer";
import { useMusicQueueStore } from "../../src/stores/musicQueue";
import { HomeShortcutButton, HOME_SHORTCUT_INSET } from "../../src/components/HomeShortcutButton";
import { isDeepScreenPath, isLibraryGridPath, HOME_PATH } from "../../src/lib/homeShortcut";
import { ErrorBoundary } from "../../src/components/ErrorBoundary";
import { DemoBanner } from "../../src/components/DemoBanner";
import { ProfileLockScreen } from "../../src/components/ProfileLockScreen";
import { InterruptedPlaybackPrompt } from "../../src/components/InterruptedPlaybackPrompt";
import { takeInterrupted, resumeRoute, type InterruptedPlayback } from "../../src/lib/interruptedPlayback";
import { ensureAccessToken } from "../../src/lib/auth-refresh";
import { ScreenState } from "../../src/components/ScreenState";
import { logger } from "../../src/lib/log";

const authLog = logger("auth");
import { resolveServerUrl } from "../../src/lib/server-config";
import { initI18n } from "../../src/i18n";
import { useTheme } from "../../src/providers/ThemeProvider";

// A screen opened straight from outside - a link, a Cast load, a device
// command landing in the player - used to be the whole stack: Back had
// nothing to pop to, and the player's own fallback handed the viewer a media
// screen that was the whole stack in turn. Anchoring the group on the tabs
// puts the home under every such entry, so Back always ends there.
export const unstable_settings = { anchor: "(tabs)" };

function isTokenExpired(token: string): boolean {
  try {
    const tokenParts = token.split(".");
    if (tokenParts.length < 3 || !tokenParts[1]) return true;
    const payload = JSON.parse(atob(tokenParts[1].replace(/-/g, "+").replace(/_/g, "/")));
    return typeof payload.exp === "number" && payload.exp < Date.now() / 1000;
  } catch {
    return true;
  }
}

export default function AuthLayout() {
  const theme = useTheme();
  // Each expired token gets its own renewal: a verdict reached for an earlier
  // token says nothing about this one.
  const [renewal, setRenewal] = useState<{ token: string; outcome: "done" | "unavailable" } | null>(null);
  const [renewalAttempt, setRenewalAttempt] = useState(0);
  const staleRenewalsRef = useRef(0);
  const accessToken = useAuthStore((s) => s.accessToken);
  const profileId = useAuthStore((s) => s.profileId);
  const logout = useAuthStore((s) => s.logout);
  const hasServer = useServerListStore((s) => s.activeServerId !== null);
  const pathname = usePathname();
  const musicBarShown = useMusicQueueStore((s) => s.currentIndex >= 0 && s.currentIndex < s.queue.length);
  // Register this client as a Play On target. No-ops when not
  // authenticated (the hook bails if accessToken/serverUrl are absent),
  // so calling it before the redirect-on-no-auth guard is safe.
  useDeviceRegistration();
  useProfileSettingsFollower();
  // Cast Connect: this television answers casts itself, with its own player.
  // Same placement rationale as the registration above - the hook no-ops
  // until there is a session to mirror, so it is safe before the guards.
  useCastConnectReceiver();
  // Second chance for the translation catalogue, as on the phone: a boot whose
  // single fetch failed (the NAS was asleep) otherwise kept the pre-connect
  // strings for the whole session. initI18n no-ops once the catalogue arrived.
  useEffect(() => {
    void (async () => {
      const url = await resolveServerUrl(useServerListStore.getState().getActiveServer()?.url);
      if (url) await initI18n(url);
    })();
  }, []);
  // A film the system killed mid-way (lib/interruptedPlayback.ts) is offered
  // back once per launch; a player opened meanwhile (a cast) takes precedence.
  const [interrupted, setInterrupted] = useState<InterruptedPlayback | null>(null);
  const interruptedCheckedRef = useRef(false);
  useEffect(() => {
    if (!profileId || interruptedCheckedRef.current) return;
    interruptedCheckedRef.current = true;
    void takeInterrupted(profileId).then(setInterrupted);
  }, [profileId]);
  const onPlayer = pathname.startsWith("/player");
  useEffect(() => {
    if (onPlayer) setInterrupted(null);
  }, [onPlayer]);
  // Foreground presence beats for the admin "online" panel - enabled only
  // once fully authenticated (hooks can't sit after the guards below).
  usePresenceHeartbeat(!!accessToken && !isTokenExpired(accessToken) && !!profileId);

  // An expired access token is not a logged-out viewer: the refresh token
  // outlives it by design. Try the silent renewal before sending a TV back to
  // a password form it has no keyboard for.
  // Only the server REFUSING the refresh token ends the session. A server that
  // did not answer (network down, proxy 502, a restart during a deployment)
  // left the session alive, and logging out over it threw away a valid
  // refresh token: the TV woke up on a password form it has no keyboard for.
  // A renewal that throws (an unreadable keystore) has no token left to try:
  // sign-in, as before.
  const needsRenewal = !!accessToken && isTokenExpired(accessToken);
  const renewalState = needsRenewal && renewal?.token === accessToken ? renewal.outcome : needsRenewal ? "pending" : "done";
  // The access token runs out every few minutes of a session, and the first
  // render to find out is any navigation. Once the shell is on screen the
  // renewal runs under it: swapping it for the spinner rebuilt the screen and
  // unmounted the music player, which restarted its track from the start.
  const [shellShown, setShellShown] = useState(false);
  const signedIn = !!accessToken && !!profileId;
  useEffect(() => {
    if (!signedIn) setShellShown(false);
    else if (!needsRenewal) setShellShown(true);
  }, [signedIn, needsRenewal]);
  const renewsUnderShell = shellShown && renewalState === "pending";
  useEffect(() => {
    if (!needsRenewal || !accessToken) return;
    const token = accessToken;
    let cancelled = false;
    void ensureAccessToken().then((state) => {
      if (cancelled) return;
      authLog.info(`renewal: ${state}`);
      if (state === "refused") logout();
      // A renewal can answer "valid" or "refreshed" while the store still
      // holds this expired token: a refresh in flight when the television
      // went to sleep resolves on wake, against a store it no longer
      // describes. That verdict is no session: renew once more, then offer
      // a retry - never the sign-in screen, the refresh token was not refused.
      if (state !== "refused" && state !== "unavailable" && useAuthStore.getState().accessToken === token) {
        authLog.warn(`renewal answered ${state} but the held token is still expired`);
        if (staleRenewalsRef.current < 1) {
          staleRenewalsRef.current += 1;
          setRenewalAttempt((n) => n + 1);
          return;
        }
        setRenewal({ token, outcome: "unavailable" });
        return;
      }
      staleRenewalsRef.current = 0;
      setRenewal({ token, outcome: state === "unavailable" ? "unavailable" : "done" });
    }).catch((err) => {
      console.warn("evey-auth renewal", err);
      if (cancelled) return;
      logout();
      setRenewal({ token, outcome: "done" });
    });
    return () => { cancelled = true; };
  }, [needsRenewal, accessToken, renewalAttempt, logout]);

  if (renewalState === "pending" && !renewsUnderShell) {
    return (
      <View style={{ flex: 1, justifyContent: "center", alignItems: "center", backgroundColor: theme.colors.bg }}>
        <ActivityIndicator color={theme.colors.accent} size="large" />
      </View>
    );
  }
  if (renewalState === "unavailable") {
    return <ScreenState error onRetry={() => { setRenewal(null); setRenewalAttempt((n) => n + 1); }} />;
  }

  // Every way the session really ends (a refused refresh, an unreadable
  // keystore) clears the token first. An expired token still held here is a
  // renewal that did not land: retry, keep the refresh token.
  if (accessToken && isTokenExpired(accessToken) && !renewsUnderShell) {
    authLog.warn("token still expired after renewal: offering a retry");
    return <ScreenState error onRetry={() => { setRenewal(null); setRenewalAttempt((n) => n + 1); }} />;
  }
  if (!accessToken) {
    authLog.warn("leaving for login: no token");
    // No active server left: it was just removed, there is nothing to sign in to.
    return <Redirect href={hasServer ? "/login" : "/server-connect"} />;
  }
  if (!profileId) return <Redirect href="/profile-select" />;

  const deepScreen = isDeepScreenPath(pathname);
  // While an album plays, its bar floats over the bottom edge: the screen
  // above and the home shortcut keep that band clear.
  const musicBarInset = musicBarShown ? TV_MUSIC_BAR_HEIGHT : 0;
  // The slideshow is the one deep screen that must stay edge to edge: a band
  // of background under a full-bleed photo would be a frame nobody asked for.
  const fullBleed = pathname.startsWith("/photos/slideshow");
  // A library's grid pads itself for the band instead: its rows run under
  // the shortcut, so the row below the focused one stays in view.
  const padsItself = isLibraryGridPath(pathname);

  return (
    <View style={{ flex: 1 }}>
      <DemoBanner />
      {/* A boundary HERE, not only at the root: one at the root turns any
          render error into a blank application, taking the music player and
          the way home with it. Contained at this level, a broken screen shows
          its own recovery card while the shell around it keeps working. */}
      {/* The theme is painted by the navigation card itself (contentStyle),
          not by a wrapper under it: each opaque full-screen layer is a 1080p
          fill the television's GPU pays on every frame, and the home was
          stacking four of them (overdraw measured on the box).
          The wrapper only paints the inset band below a deep screen, which is
          its own padding and would otherwise show white (box). */}
      <View style={{ flex: 1, backgroundColor: deepScreen && !fullBleed ? theme.colors.bg : undefined, paddingBottom: (deepScreen && !fullBleed && !padsItself ? HOME_SHORTCUT_INSET : 0) + musicBarInset }}>
        <ErrorBoundary>
          <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: theme.colors.bg } }} />
        </ErrorBoundary>
      </View>
      {/* Not over the slideshow: the remote is read there as keys, and the
          shortcut, the one thing to focus, took OK for itself. */}
      {deepScreen && !fullBleed && (
        <HomeShortcutButton onPress={() => router.replace(HOME_PATH as never)} bottomOffset={musicBarInset} />
      )}
      <TVMusicPlayer />
      <InterruptedPlaybackPrompt
        mark={onPlayer ? null : interrupted}
        onResume={() => {
          if (!interrupted) return;
          setInterrupted(null);
          router.push(resumeRoute(interrupted) as never);
        }}
        onDismiss={() => setInterrupted(null)}
      />
      <ProfileLockScreen />
    </View>
  );
}
