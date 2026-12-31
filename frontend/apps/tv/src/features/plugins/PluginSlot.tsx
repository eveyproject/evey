import { useCallback, useEffect, useRef, useState } from "react";
import { View, Text, Pressable, StyleSheet, findNodeHandle, useTVEventHandler, useWindowDimensions, type ViewInstance } from "react-native";
import { router, useFocusEffect } from "expo-router";
import { useTranslation } from "react-i18next";
import { isAllowedNavPath, resolveSduiEntries, resolveSlotEntries, usePluginList, usePluginSlotEntries, type SlotEntry } from "@evey/client";
import { PluginWebView } from "@evey/client/native/PluginWebView";
import { diskBundleCache } from "@evey/client/native/pluginBundleCache";
import { useTheme } from "../../providers/ThemeProvider";
import { useServerUrl } from "../../hooks/useServerUrl";
import { homeWidgetBudget } from "../../lib/tvLayout";
import { useRemoteActivity } from "../../hooks/useRemoteActivity";
import { SduiSurface } from "../sdui/SduiSurface";
import { FONT_SIZE } from "@evey/theme";

// The host (WebView, bridge, RPC, protocol rules) is @evey/client's; what is
// this app's is below: the television's slot budget, its focus rule, and the
// one place a plugin may send the viewer here: a title's page.
export { usePluginList, usePluginSlotEntries };
export type { SlotEntry } from "@evey/client";

// The height the host recommends for a slot on this surface: the home's
// widget budget, so every home widget lands the same size without knowing
// where it runs; a plugin with an opinion still resizes.
export function suggestedSlotHeight(slot: string, panelHeight: number): number | undefined {
  if (slot !== "home.section") return undefined;
  return homeWidgetBudget(panelHeight);
}

// How long the remote stays untouched before a widget animates again: long
// enough to span the pause between two presses of someone browsing, or the
// animation restarts under each press and the next one lands on a busy frame.
const REMOTE_QUIET_MS = 5000;
// How long the remote stays untouched before the boot wait below starts.
const BOOT_QUIET_MS = 1200;
// How long after a key the page has finished scrolling, before a widget
// checks whether it is still on screen.
const SCROLL_SETTLE_MS = 350;
// How long the remote stays untouched before a widget is first started.
const BOOT_IDLE_MS = 2500;
// How long the screen may be covered (by the player, as a rule) before its
// widget's WebView is let go. A look at a title's page and back (even a long
// read of its synopsis) keeps it; a film does not: its browser engine, its
// images and its canvas are memory the video needs on a modest set.
const PARK_AFTER_MS = 60_000;

interface PluginSlotProps {
  /** Slot name declared in the plugin manifest (e.g. "home.section"). */
  name: string;
  /** Per-slot context forwarded as the init payload `context`. */
  context?: Record<string, unknown>;
  /** When set, only render the plugin with this id matching the slot. */
  pluginId?: string;
  /** Skip these plugins (the home renders them elsewhere, at their own position). */
  excludeRegistered?: Set<string>;
}

/**
 * TV parity with web's PluginSlot (ADR 0021, phase 1). Each matching plugin
 * gets its own WebView running the plugin's frontend bundle in isolation.
 * A WebView never holds the D-pad's focus here (plugins/withWidgetFocusGuard.js
 * clears it on every key), so a widget with controls is driven from outside:
 * the box around it takes the focus and hands the remote's keys to the page.
 * A display-only widget stays out of the D-pad's way.
 *
 * A plugin that fills the slot with a server-driven UI surface (ADR 0021,
 * phase 2) is drawn after the frames with the app's own views: its controls
 * are focusable cards, with nothing to hand the remote over to.
 */
export function PluginSlot({ name, context, pluginId, excludeRegistered }: PluginSlotProps) {
  const { data, isError } = usePluginList();
  const matches = resolveSlotEntries(data?.plugins, name, { pluginId, excludeRegistered });
  const native = resolveSduiEntries(data?.plugins, name, { pluginId, excludeRegistered });

  // A failed plugin LIST must not pose as "no plugins here" - same
  // failure-shown-as-empty contract as web/mobile, same i18n key as the
  // per-module load error.
  if (isError) return <PluginSlotError />;
  if (matches.length === 0 && native.length === 0) return null;

  return (
    <>
      {matches.map((m) => (
        <PluginSlotEntry key={m.pluginId} slot={name} entry={m} context={context} />
      ))}
      {native.map((m) => (
        <SduiSurface key={`sdui:${m.pluginId}`} pluginId={m.pluginId} slot={name} context={context} />
      ))}
    </>
  );
}

type Direction = "left" | "right" | "up" | "down";
const ARROW: Record<Direction, string> = { left: "ArrowLeft", right: "ArrowRight", up: "ArrowUp", down: "ArrowDown" };
const KEY_ACTION_DOWN = 0;
const KEY_ACTION_UP = 1;
// How long the box waits for the release of the key that brought the focus in.
const ENTRY_WAIT_MS = 400;

/**
 * The arrows the widget's box keeps for its page instead of letting the focus
 * leave. One control: none, the arrows move on as from any card, OK presses
 * it. Several: every arrow goes to the page, until the page leaves one unused
 * - that direction is then let go, and the next press in it leaves the widget.
 */
export function trappedDirections(controls: number, released: ReadonlySet<Direction>): Direction[] {
  if (controls < 2) return [];
  return (["left", "right", "up", "down"] as Direction[]).filter((d) => !released.has(d));
}

// A plugin's evey.navigate() on the television: a title's page, the one
// screen of the shared navigation surface this app has under the same path.
// Anything else is dropped rather than guessed.
export function tvPluginNavTarget(path: string): string | null {
  if (!isAllowedNavPath(path)) return null;
  const m = /^\/media\/([A-Za-z0-9_-]+)$/.exec(path);
  return m ? `/media/${m[1]}` : null;
}

// One mounted plugin. The hooks the host needs (panel, theme, server) run
// here, not in PluginSlot: a slot with no plugin must cost the screen nothing.
function PluginSlotEntry({ slot, entry, context }: { slot: string; entry: SlotEntry; context?: Record<string, unknown> }) {
  const theme = useTheme();
  const serverUrl = useServerUrl();
  const { height: windowHeight } = useWindowDimensions();
  // The screen under the player stays mounted, and so did its WebView, its
  // timers and its WebGL, sharing the GPU with the video. Left, the widget is
  // hidden and its frames held, not unmounted: tearing a WebView down as the
  // next screen loads, then booting its bundle and WebGL again on the way
  // back, cost both screens their opening.
  const [screenFocused, setScreenFocused] = useState(true);
  useFocusEffect(
    useCallback(() => {
      setScreenFocused(true);
      return () => setScreenFocused(false);
    }, []),
  );
  // While the remote moves the focus the widget's animation stands still: a
  // WebGL frame it draws is one the app's own frame waits for, which froze the
  // D-pad on a modest set. It resumes once the remote has been quiet for a moment.
  const remoteActive = useRemoteActivity(REMOTE_QUIET_MS);
  // Held frames are not enough: the app draws the WebView itself, on every
  // one of its own frames, wherever the WebView sits. Scrolled off screen (the
  // focus on a row below), it is taken out of the drawing altogether - kept
  // alive, so it comes back as it was - and its box keeps the page's height.
  const box = useRef<ViewInstance>(null);
  const boxHeight = useRef(0);
  const [onScreen, setOnScreen] = useState(true);
  const settleTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  // The remote driving the page: the box holds the focus, the page plays the keys.
  const [controls, setControls] = useState(0);
  const [focused, setFocused] = useState(false);
  const [released, setReleased] = useState<ReadonlySet<Direction>>(() => new Set());
  const [selfTag, setSelfTag] = useState<number | undefined>(undefined);
  const pressable = useRef<ViewInstance>(null);
  const remoteKey = useRef<((key: string) => void) | null>(null);
  const trapped = trappedDirections(controls, released);
  const trappedRef = useRef(trapped);
  trappedRef.current = trapped;
  const [remoteOn, setRemoteOn] = useState(false);
  const entering = useRef(false);
  const entryTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const lastArrow = useRef<Direction | undefined>(undefined);
  const arrive = useCallback((dir: Direction | undefined) => {
    entering.current = false;
    if (entryTimer.current) clearTimeout(entryTimer.current);
    entryTimer.current = null;
    lastArrow.current = dir;
    setRemoteOn(true);
  }, []);
  useEffect(
    () => () => {
      if (entryTimer.current) clearTimeout(entryTimer.current);
    },
    [],
  );
  const downSeen = useRef<Direction | undefined>(undefined);
  const remoteOnRef = useRef(false);
  remoteOnRef.current = remoteOn;
  useTVEventHandler(
    useCallback((evt: { eventType?: string; eventKeyAction?: number | string }) => {
      const dir = evt.eventType as Direction;
      const action = Number(evt.eventKeyAction);
      // The press that brought the focus here reaches this handler on its
      // release only, after the box took the focus: it tells where the remote
      // came in by, and it is not a key for the page.
      if (entering.current && dir in ARROW) {
        if (action === KEY_ACTION_DOWN) return;
        arrive(dir);
        return;
      }
      // A key that keeps the focus where it is reaches here on its release
      // only (measured on Android TV); one press is one key for the page.
      if (remoteOnRef.current && dir in ARROW && trappedRef.current.includes(dir)) {
        if (Number.isNaN(action) || action === KEY_ACTION_DOWN) {
          downSeen.current = dir;
          remoteKey.current?.(ARROW[dir]);
        } else if (action === KEY_ACTION_UP) {
          if (downSeen.current !== dir) remoteKey.current?.(ARROW[dir]);
          downSeen.current = undefined;
        }
      }
      if (settleTimer.current) clearTimeout(settleTimer.current);
      settleTimer.current = setTimeout(() => {
        box.current?.measureInWindow((_x, y, _w, h) => setOnScreen(y + h > 0 && y < windowHeight));
      }, SCROLL_SETTLE_MS);
    }, [windowHeight, arrive]),
  );
  const onRemoteKeyResult = useCallback((key: string, handled: boolean) => {
    const dir = (Object.keys(ARROW) as Direction[]).find((d) => ARROW[d] === key);
    if (!dir) return;
    setReleased((prev) => {
      if (handled) return prev.size === 0 ? prev : new Set();
      if (prev.has(dir)) return prev;
      const next = new Set(prev);
      next.add(dir);
      return next;
    });
  }, []);
  useEffect(
    () => () => {
      if (settleTimer.current) clearTimeout(settleTimer.current);
    },
    [],
  );
  // A widget's first start boots a browser engine and its bundle: measured on
  // a modest set, seconds of frozen main thread right as the home appeared,
  // the moment the viewer starts moving. It waits for the remote to rest.
  const [booted, setBooted] = useState(false);
  const remoteBusy = useRemoteActivity(BOOT_QUIET_MS);
  useEffect(() => {
    if (booted || remoteBusy || !screenFocused) return;
    const t = setTimeout(() => setBooted(true), BOOT_IDLE_MS);
    return () => clearTimeout(t);
  }, [booted, remoteBusy, screenFocused]);
  // Covered for long, the widget is unmounted, and booted again (once the
  // remote rests) when its screen is back.
  useEffect(() => {
    if (screenFocused || !booted) return;
    const t = setTimeout(() => setBooted(false), PARK_AFTER_MS);
    return () => clearTimeout(t);
  }, [screenFocused, booted]);
  const suggestedHeight = suggestedSlotHeight(slot, windowHeight);
  if (!booted) return <View style={{ height: boxHeight.current || suggestedHeight || 0 }} />;
  const shown = screenFocused && onScreen;
  // The widget the remote is in keeps moving: its keys are for it.
  const framesHeld = (remoteActive && !focused) || !shown;
  return (
    <View
      ref={box}
      collapsable={false}
      style={shown ? undefined : { height: boxHeight.current || suggestedHeight || 0 }}
      onLayout={(e) => {
        if (shown) boxHeight.current = e.nativeEvent.layout.height;
      }}
    >
      <Pressable
        ref={pressable as never}
        style={shown ? undefined : { display: "none" }}
        focusable={shown && controls > 0}
        accessibilityRole={controls > 0 ? "button" : undefined}
        onLayout={() => setSelfTag(findNodeHandle(pressable.current) ?? undefined)}
        onFocus={() => {
          setReleased(new Set());
          setFocused(true);
          // Wait for the entering key's release; without one (the focus put
          // here by the app), the page takes the remote after a moment anyway.
          entering.current = true;
          if (entryTimer.current) clearTimeout(entryTimer.current);
          entryTimer.current = setTimeout(() => arrive(undefined), ENTRY_WAIT_MS);
        }}
        onBlur={() => {
          entering.current = false;
          if (entryTimer.current) clearTimeout(entryTimer.current);
          setFocused(false);
          setRemoteOn(false);
        }}
        onPress={() => remoteKey.current?.("Enter")}
        nextFocusLeft={trapped.includes("left") ? selfTag : undefined}
        nextFocusRight={trapped.includes("right") ? selfTag : undefined}
        nextFocusUp={trapped.includes("up") ? selfTag : undefined}
        nextFocusDown={trapped.includes("down") ? selfTag : undefined}
      >
        <PluginWebView
          pluginId={entry.pluginId}
          version={entry.version}
          slot={slot}
          entryPath={entry.entryPath}
          externalFetch={entry.externalFetch}
          context={context}
          surface="tv"
          serverUrl={serverUrl}
          theme={{ text: theme.colors.text, textMuted: theme.colors.textMuted, accent: theme.colors.accent, bg: theme.colors.bg }}
          suggestedHeight={suggestedHeight}
          viewportHeight={Math.round(windowHeight)}
          focusable={false}
          remoteControl
          remoteFocused={remoteOn && shown}
          remoteEntry={lastArrow.current}
          remoteKeyRef={remoteKey}
          onRemoteControls={setControls}
          onRemoteKeyResult={onRemoteKeyResult}
          framesHeld={framesHeld}
          bundleCache={diskBundleCache}
          onNavigate={(path) => {
            const target = tvPluginNavTarget(path);
            if (target) router.push(target as never);
          }}
        />
        {focused ? <View pointerEvents="none" style={[styles.focusRing, { borderColor: theme.colors.accent }]} /> : null}
      </Pressable>
    </View>
  );
}

function PluginSlotError() {
  const { t } = useTranslation();
  const theme = useTheme();
  return (
    <View style={styles.error}>
      <Text style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.xs }}>
        {t("admin.plugin.frontLoadError", "Failed to load plugin")}
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  // The whole widget holds the remote: a frame says so, the page rings the control.
  focusRing: {
    ...StyleSheet.absoluteFill,
    borderWidth: 3,
    borderRadius: 12,
  },
  error: {
    paddingVertical: 8,
    paddingHorizontal: 16,
  },
});
