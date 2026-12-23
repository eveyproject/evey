import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { View, ActivityIndicator, Text, StyleSheet } from "react-native";
import { WebView, type WebViewMessageEvent } from "react-native-webview";
import { useTranslation } from "react-i18next";
import { eveyFetch, eveyFetchRaw } from "@evey/api";
import { useAuthStore, toast } from "@evey/store";
import { BRIDGE_SCRIPT } from "../plugins/bridgeScript";
import {
  buildConnectSrc,
  buildInitPayload,
  clampSlotHeight,
  createToastLimiter,
  inlineScriptSafe,
  isLightBackground,
  isValidPluginId,
  parseHostMessage,
} from "../plugins/hostProtocol";
import { ADMIN_CONFIG_SLOT, createPluginRpc } from "../plugins/pluginRpc";
import { slotHidesErrors } from "../plugins/slotEntries";
import { markPluginSaturated } from "../plugins/pluginSaturation";
import { budgetScript, frameBudgetFor } from "../plugins/frameBudget";
import { createBudgetReporter, reportRendererGone } from "../plugins/budgetReporter";
import { clientLogger } from "../log";

const log = clientLogger("plugin");

/** Fresh WebViews a plugin gets after its engine died, before it is taken off. */
export const MAX_RENDERER_RESTARTS = 2;

/** Longest wait for an idle period before the plugin is allowed to load anyway. */
const IDLE_WAIT_MS = 500;

/** A persistent store for downloaded bundles; the phone has one, the TV does not. */
export interface BundleCache {
  read(pluginId: string, entryPath: string): Promise<{ code: string; etag: string | null } | null>;
  write(pluginId: string, entryPath: string, code: string, etag: string | null): Promise<void>;
}

export interface PluginWebViewTheme {
  text: string;
  textMuted: string;
  accent: string;
  bg: string;
}

export interface PluginWebViewProps {
  pluginId: string;
  /** The plugin's version, named in its budget reports. */
  version?: string;
  slot: string;
  entryPath: string;
  externalFetch: string[];
  context?: Record<string, unknown>;
  /** "mobile" or "tv": a plugin lays itself out for the surface it runs on. */
  surface: string;
  serverUrl: string;
  theme: PluginWebViewTheme;
  /** The height the host recommends for this slot; a plugin that never resizes opens at it. */
  suggestedHeight?: number;
  /** The panel height, when the surface tells plugins about it (TV). */
  viewportHeight?: number;
  /** Disk cache for the bundle (stale-while-revalidate on the ETag); none = network every mount. */
  bundleCache?: BundleCache;
  /** Where a plugin's evey.navigate() may take the user; absent = navigation is dropped. */
  onNavigate?: (path: string) => void;
  /** Keep the slot out of the D-pad focus order (TV). */
  focusable?: boolean;
  /**
   * The remote drives the page from outside (TV): the page counts its
   * controls, rings the one under the remote, and plays the keys the host
   * hands it through remoteKeyRef. A WebView never holds the D-pad's focus on
   * the television (see apps/tv/plugins/withWidgetFocusGuard.js), so the box
   * around it does and passes the keys on.
   */
  remoteControl?: boolean;
  /** The box around the WebView holds the remote's focus: the page shows its ring. */
  remoteFocused?: boolean;
  /** The arrow the remote came in by ("up", "down", "left", "right"): where it lands in the page. */
  remoteEntry?: string;
  /** Filled with the function that plays one key ("ArrowLeft", "Enter"...) in the page. */
  remoteKeyRef?: { current: ((key: string) => void) | null };
  /** How many controls the remote can reach in the page, on every change. */
  onRemoteControls?: (count: number) => void;
  /** Whether the page used a key the host handed it. */
  onRemoteKeyResult?: (key: string, handled: boolean) => void;
  /**
   * Holds the plugin's animations while true (requestAnimationFrame, CSS
   * animations, Web Animations); what it last drew stays on screen. The TV
   * sets it while the remote is in use: every frame a widget draws is one the
   * app's own frame waits for, and on a modest set that froze the D-pad until
   * Android killed the app.
   */
  framesHeld?: boolean;
  /** In the admin.plugin.config slot: called once the plugin saved its server config. */
  onConfigSaved?: () => void;
}

// Installed before the plugin's bundle: requestAnimationFrame callbacks are
// queued while the host holds frames and handed back, all at once, on release.
// CSS animations are paused by a style and the page's running Web Animations
// by pause(); only the ones the hold paused play again. CSS transitions run
// out on their own, they are short.
const FRAME_HOLD_SCRIPT = `(function(){
  var raf = window.requestAnimationFrame.bind(window);
  var queued = [];
  var held = false;
  var style = null;
  var paused = [];
  var fromCss = function (a) {
    return (typeof CSSAnimation !== "undefined" && a instanceof CSSAnimation) ||
      (typeof CSSTransition !== "undefined" && a instanceof CSSTransition);
  };
  window.requestAnimationFrame = function (cb) {
    if (held) { queued.push(cb); return 0; }
    return raf(cb);
  };
  window.__eveyHoldFrames = function (on) {
    on = !!on;
    if (on === held) return;
    held = on;
    window.__eveyFramesHeld = held;
    if (held) {
      style = document.createElement("style");
      style.textContent = "*,*::before,*::after{animation-play-state:paused !important;}";
      (document.head || document.documentElement).appendChild(style);
      paused = [];
      var all = document.getAnimations ? document.getAnimations() : [];
      for (var j = 0; j < all.length; j++) {
        if (all[j].playState === "running" && !fromCss(all[j])) { all[j].pause(); paused.push(all[j]); }
      }
      return;
    }
    if (style && style.parentNode) style.parentNode.removeChild(style);
    style = null;
    var p = paused;
    paused = [];
    for (var k = 0; k < p.length; k++) { try { p[k].play(); } catch (e) {} }
    var q = queued;
    queued = [];
    for (var i = 0; i < q.length; i++) raf(q[i]);
  };
})();`;

// Installed for remoteControl: the page's side of driving it with the remote
// while the WebView itself never has the focus. Without that focus the page
// draws no :focus style, so the host rings the active control itself.
const REMOTE_SCRIPT = `(function(){
  var rn = window.ReactNativeWebView;
  if (!rn || !rn.postMessage) return;
  var SEL = 'button:not([disabled]),a[href],input:not([type="hidden"]),select,textarea,[tabindex]';
  var MARK = "data-evey-remote-focus";
  var on = false;
  function post(m) { rn.postMessage(JSON.stringify(m)); }
  // Reachable by the keyboard (a tabindex of -1 is not) and drawn.
  function controls() {
    var out = [];
    var all = document.querySelectorAll(SEL);
    for (var i = 0; i < all.length; i++) {
      var el = all[i];
      if (el.tabIndex < 0 || el.getClientRects().length === 0) continue;
      if (window.getComputedStyle(el).visibility === "hidden") continue;
      out.push(el);
    }
    return out;
  }
  function active() {
    var a = document.activeElement;
    return a && a !== document.body && a !== document.documentElement ? a : null;
  }
  function mark() {
    var old = document.querySelectorAll("[" + MARK + "]");
    for (var i = 0; i < old.length; i++) old[i].removeAttribute(MARK);
    var a = active();
    if (on && a) a.setAttribute(MARK, "");
  }
  // The control nearest the edge the remote came in by: pressing up from the
  // row below lands on the bottom one, down from above on the top one.
  function entry(list, from) {
    var best = list[0], score = -Infinity;
    for (var i = 0; i < list.length; i++) {
      var r = list[i].getBoundingClientRect();
      var cy = r.top + r.height / 2, cx = r.left + r.width / 2;
      var v = from === "up" ? cy : from === "down" ? -cy : from === "left" ? cx : from === "right" ? -cx : -i;
      if (v > score) { score = v; best = list[i]; }
    }
    return best;
  }
  // Arriving, the remote lands on a control; while it stays, the page moves
  // the focus as it likes and a control only takes it back once nothing holds it.
  function settle(arriving, from) {
    var list = controls();
    if (on && list.length && (arriving || !active())) entry(list, from).focus({ preventScroll: true });
    mark();
  }
  var last = -1, pending = false;
  function check() {
    pending = false;
    var n = controls().length;
    if (n !== last) { last = n; post({ type: "interactive", value: n > 0, count: n }); }
    settle();
  }
  function soon() { if (!pending) { pending = true; setTimeout(check, 250); } }
  window.__eveyRemote = {
    focus: function (v, from) { on = !!v; settle(on, from); },
    key: function (k) {
      if (!on) return;
      var t = active() || document.body;
      var e = new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true });
      t.dispatchEvent(e);
      var handled = e.defaultPrevented || active() !== (t === document.body ? null : t);
      if (k === "Enter" && !e.defaultPrevented && t !== document.body && t.click) { t.click(); handled = true; }
      settle();
      post({ type: "remote-key", key: k, handled: handled });
    }
  };
  document.addEventListener("focusin", mark);
  document.addEventListener("DOMContentLoaded", function () {
    check();
    new MutationObserver(soon).observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ["disabled", "tabindex", "href", "class", "style", "hidden"] });
  });
})();`;

/**
 * A plugin's frontend bundle in its own WebView, on the phone and on the
 * television. The postMessage bridge mirrors the web iframe protocol 1:1 so
 * plugins built for web run unchanged here; the rules of that protocol (what
 * a plugin may do, how far it may grow, how often it may toast, which
 * endpoints it may reach) come from the shared host modules.
 */
export function PluginWebView({
  pluginId,
  slot,
  entryPath,
  externalFetch,
  context,
  surface,
  serverUrl,
  theme,
  suggestedHeight,
  viewportHeight,
  bundleCache,
  onNavigate,
  focusable,
  remoteControl = false,
  remoteFocused = false,
  remoteEntry,
  remoteKeyRef,
  onRemoteControls,
  onRemoteKeyResult,
  framesHeld = false,
  onConfigSaved,
  version,
}: PluginWebViewProps) {
  const { t, i18n } = useTranslation();
  const accessToken = useAuthStore((s) => s.accessToken);
  const webviewRef = useRef<WebView<object>>(null);
  const [bundleCode, setBundleCode] = useState<string | null>(null);
  const [pluginConfig, setPluginConfig] = useState<Record<string, unknown>>({});
  const [height, setHeight] = useState(suggestedHeight ?? 120);
  const [error, setError] = useState(false);
  // Three-stage gate before we mount the WebView and download a bundle that
  // can run into 1+ MB on plugins that ship a 3D engine:
  //   1. `interactionsDone` - wait for any in-flight RN animation/transition
  //      to settle (the first idle period).
  //   2. `inViewport` - wait until the host laid out our container (height>0
  //      means the parent scroll/list resolved our position). Keeps a plugin
  //      below the fold from running until the user scrolls there.
  //   3. the cache - if a cached bundle is on disk, skip the network
  //      altogether and feed it straight to the WebView.
  const [interactionsDone, setInteractionsDone] = useState(false);
  const [inViewport, setInViewport] = useState(false);
  const armed = interactionsDone && inViewport;
  const initSent = useRef(false);
  // The page's browser engine dead under it (crashed, or killed for memory):
  // that WebView can never draw again, and Android wants it gone. A fresh one
  // replaces it, a bounded number of times: a widget whose engine keeps dying
  // is taken off the screen rather than restarted for ever next to the video.
  const [rendererLives, setRendererLives] = useState(0);
  // A death while the widget is hidden (the player above it: the very moment
  // memory is short) waits for the widget to be shown again before a new
  // engine starts, rather than booting one behind the video.
  const [rendererDead, setRendererDead] = useState(false);
  const framesHeldRef = useRef(framesHeld);
  framesHeldRef.current = framesHeld;
  const remoteFocusedRef = useRef(remoteFocused);
  remoteFocusedRef.current = remoteFocused;

  // The toast cap and the RPC endpoint (scoped token, endpoint allowlist)
  // are the shared host rules; only the transport is this surface's: plain
  // fetch against the server URL, the plugin token as a Bearer header.
  const limitedToast = useMemo(() => createToastLimiter(toast), []);
  const budget = useMemo(() => frameBudgetFor(surface), [surface]);
  const onBudget = useMemo(
    () => createBudgetReporter({ pluginId, version, slot, surface, budget }),
    [pluginId, version, slot, surface, budget],
  );
  const onConfigSavedRef = useRef(onConfigSaved);
  useEffect(() => { onConfigSavedRef.current = onConfigSaved; }, [onConfigSaved]);
  const rpc = useMemo(
    () =>
      createPluginRpc(pluginId, {
        request: (req) => {
          if (req.path.startsWith("/api/v1/plugins/")) {
            // The plugin's own assets go through the fetcher (its refresh, its
            // headers); the prefs and public endpoints take the raw token.
            return eveyFetchRaw({ url: req.path, method: req.method, headers: req.headers, body: req.body, authToken: req.authToken });
          }
          const headers: Record<string, string> = { ...req.headers };
          const bearer = req.authToken ?? accessToken;
          if (bearer) headers.Authorization = `Bearer ${bearer}`;
          return fetch(`${serverUrl}${req.path}`, { method: req.method, headers, body: req.body });
        },
        // No canvas in RN to downscale media.poster: the server already
        // resized it (see PLUGIN_POSTER_WIDTH); only warn past ~1.5 MB.
        posterToDataUrl: (blob) => {
          if (blob.size > 1_500_000 && process.env.NODE_ENV !== "production") {
            log.warn("media.poster: large image, no downscale on RN", blob.size);
          }
          return new Promise<string>((resolve, reject) => {
            const fr = new FileReader();
            fr.onload = () => resolve(String(fr.result));
            fr.onerror = () => reject(new Error("asset read failed"));
            fr.readAsDataURL(blob);
          });
        },
      }, {
        configWrite: slot === ADMIN_CONFIG_SLOT,
        onConfigSaved: () => onConfigSavedRef.current?.(),
      }),
    [pluginId, serverUrl, accessToken, slot],
  );

  useEffect(() => {
    const done = () => setInteractionsDone(true);
    if (typeof requestIdleCallback !== "function") {
      const timer = setTimeout(done, 0);
      return () => clearTimeout(timer);
    }
    const handle = requestIdleCallback(done, { timeout: IDLE_WAIT_MS });
    return () => cancelIdleCallback(handle);
  }, []);

  const handleLayout = useCallback((e: { nativeEvent: { layout: { height: number } } }) => {
    if (e.nativeEvent.layout.height > 0) setInViewport(true);
  }, []);

  // Fetch the plugin's saved config; same shape and endpoint as web.
  useEffect(() => {
    if (!accessToken || !armed) return;
    let cancelled = false;
    void (async () => {
      try {
        const r = await eveyFetch<{ values?: Record<string, unknown> }>({
          url: `/api/v1/plugins/${encodeURIComponent(pluginId)}/config`,
          method: "GET",
        });
        if (!cancelled) setPluginConfig(r.values ?? {});
      } catch (err) {
        if (process.env.NODE_ENV !== "production") log.warn("config fetch failed", err);
      }
    })();
    return () => { cancelled = true; };
  }, [pluginId, accessToken, armed]);

  // Read the disk cache first, fall back to network. Authorization header
  // keeps the plugin token out of any URL. The bundle is then inlined into
  // the WebView's HTML.
  useEffect(() => {
    if (!accessToken || !serverUrl || !armed) return;
    let cancelled = false;
    const controller = new AbortController();
    void (async () => {
      // 1. Try the cache - instant on warm starts.
      const cached = bundleCache ? await bundleCache.read(pluginId, entryPath) : null;
      if (cancelled) return;
      if (cached) setBundleCode(cached.code);
      // 2. Cache miss: blocking download. Cache hit: background revalidation
      // (If-None-Match) - 304 means the cached copy is current; 200 means the
      // plugin was updated in place (same id!), so refresh both the cache and
      // the widget.
      try {
        const url = `${serverUrl}/api/v1/plugins/${encodeURIComponent(pluginId)}/assets/${entryPath}`;
        const headers: Record<string, string> = { Authorization: `Bearer ${accessToken}` };
        if (cached?.etag) headers["If-None-Match"] = cached.etag;
        const res = await fetch(url, { headers, signal: controller.signal });
        if (res.status === 304) return; // cached copy confirmed current
        if (!res.ok) throw new Error(`fetch failed: ${res.status}`);
        const text = await res.text();
        if (cancelled) return;
        setBundleCode(text);
        // Best-effort persist - cache bookkeeping (ETag extraction included)
        // must never undo a bundle that just rendered successfully.
        try {
          void bundleCache?.write(pluginId, entryPath, text, res.headers.get("etag"));
        } catch {
          // cache is optional - just means a full download next launch
        }
      } catch (err: unknown) {
        if (err instanceof Error && err.name === "AbortError") return;
        // With a cached bundle already rendering, a failed revalidation
        // (offline, server restart) must not blank the widget.
        if (!cancelled && !cached) setError(true);
      }
    })();
    return () => { cancelled = true; controller.abort(); };
  }, [pluginId, entryPath, accessToken, serverUrl, armed, bundleCache]);

  const isLightTheme = useMemo(() => isLightBackground(theme.bg), [theme.bg]);

  const html = useMemo(() => {
    if (!bundleCode) return null;
    if (!isValidPluginId(pluginId)) return null;
    const baseHref = `${serverUrl}/api/v1/plugins/${pluginId}/assets/`;
    const csp = [
      "default-src 'none'",
      "script-src 'unsafe-inline'",
      "style-src 'unsafe-inline'",
      `connect-src ${buildConnectSrc(externalFetch)}`,
      "img-src data: blob: " + serverUrl,
      "font-src data:",
    ].join("; ");
    return `<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta http-equiv="Content-Security-Policy" content="${csp}">
  <base href="${baseHref}">
  <style>
    *,*::before,*::after{box-sizing:border-box;}
    /* Force the document and body to fill the WebView. Without explicit
     * width:100%, the body collapses to the natural width of its largest
     * child, and a plugin's "width:100%" container then resolves against
     * that collapsed body - Three.js canvases ended up at ~80px wide. */
    html,body{margin:0;padding:0;width:100%;height:100%;background:transparent;color:${theme.text};font-family:-apple-system,BlinkMacSystemFont,sans-serif;font-size:14px;}
  </style>
  <script>${BRIDGE_SCRIPT}</script>
  <script>${FRAME_HOLD_SCRIPT}</script>
  <script>${budgetScript(budget)}</script>${remoteControl ? `
  <style>[data-evey-remote-focus]{outline:3px solid ${theme.accent} !important;outline-offset:3px !important;}</style>
  <script>${REMOTE_SCRIPT}</script>` : ""}
</head>
<body>
  <script>${inlineScriptSafe(bundleCode)}</script>
</body>
</html>`;
  }, [bundleCode, externalFetch, pluginId, serverUrl, theme.text, theme.accent, remoteControl, budget]);

  // The page keeps its own state across a reload of the same html, so the
  // hold is sent again whenever either changes.
  useEffect(() => {
    if (!html) return;
    webviewRef.current?.injectJavaScript(`window.__eveyHoldFrames && window.__eveyHoldFrames(${framesHeld}); true;`);
  }, [framesHeld, html]);

  useEffect(() => {
    if (!rendererDead || framesHeld) return;
    setRendererDead(false);
    setRendererLives((n) => n + 1);
  }, [rendererDead, framesHeld]);

  // The remote's side of the page (remoteControl): whether the box holds the
  // focus, and the keys it hands on. Sent again with a reloaded html.
  // The entry is read when the focus arrives, not each time it changes.
  const remoteEntryRef = useRef(remoteEntry);
  remoteEntryRef.current = remoteEntry;
  useEffect(() => {
    if (!html || !remoteControl) return;
    webviewRef.current?.injectJavaScript(
      `window.__eveyRemote && window.__eveyRemote.focus(${remoteFocused}, ${JSON.stringify(remoteEntryRef.current ?? "")}); true;`,
    );
  }, [remoteFocused, remoteControl, html]);
  useEffect(() => {
    if (!remoteKeyRef) return;
    remoteKeyRef.current = (key: string) => {
      webviewRef.current?.injectJavaScript(`window.__eveyRemote && window.__eveyRemote.key(${JSON.stringify(key)}); true;`);
    };
    return () => {
      remoteKeyRef.current = null;
    };
  }, [remoteKeyRef]);

  // Host -> guest travels as an injected window.postMessage, so the same
  // bridge listener that receives parent messages on web works unchanged.
  const post = useCallback((payload: Record<string, unknown>) => {
    webviewRef.current?.injectJavaScript(`window.postMessage(${JSON.stringify(payload)}, "*"); true;`);
  }, []);

  const handleMessage = useCallback((e: WebViewMessageEvent) => {
    const msg = parseHostMessage(e.nativeEvent.data);
    if (!msg) return;
    switch (msg.type) {
      case "ready":
        if (initSent.current) return;
        initSent.current = true;
        // A fresh engine (after the last one died) knows nothing of the hold
        // or of the remote: the page is told again once it is listening.
        if (rendererLives > 0) {
          webviewRef.current?.injectJavaScript(`window.__eveyHoldFrames && window.__eveyHoldFrames(${framesHeldRef.current}); true;`);
          if (remoteControl) {
            webviewRef.current?.injectJavaScript(
              `window.__eveyRemote && window.__eveyRemote.focus(${remoteFocusedRef.current}, ${JSON.stringify(remoteEntryRef.current ?? "")}); true;`,
            );
          }
        }
        post(buildInitPayload({
          context,
          config: pluginConfig,
          locale: i18n.language,
          theme: isLightTheme ? "light" : "dark",
          surface,
          suggestedHeight,
          viewportHeight,
        }));
        return;
      case "navigate":
        onNavigate?.(msg.path);
        return;
      case "external":
        // Web only: a native host has no click to tie the opening to, so
        // a plugin could open pages on its own.
        return;
      case "toast":
        limitedToast(msg.level, msg.message);
        return;
      case "resize":
        setHeight(clampSlotHeight(msg.height, 60));
        return;
      case "interactive":
        onRemoteControls?.(msg.count);
        return;
      case "remote-key":
        onRemoteKeyResult?.(msg.key, msg.handled);
        return;
      case "budget":
        onBudget(msg);
        return;
      case "saturation":
        // The device fell behind on this module: a plugin in automatic
        // interface mode is drawn natively here from now on.
        log.warn(`saturation: ${pluginId} ${slot} ${surface}: ${msg.delivered} of ${msg.fps} frames/s`);
        markPluginSaturated(pluginId);
        return;
      case "rpc": {
        const id = msg.id;
        rpc.call(msg.method, msg.args)
          .then((data) => post({ type: "rpc-result", id, ok: true, data }))
          .catch((err: Error) => post({ type: "rpc-result", id, ok: false, error: err.message }));
        return;
      }
    }
  }, [context, pluginConfig, i18n.language, isLightTheme, surface, suggestedHeight, viewportHeight, onNavigate, limitedToast, rpc, post, onRemoteControls, onRemoteKeyResult, onBudget, rendererLives, remoteControl, pluginId, slot]);

  const onRenderProcessGone = (e: { nativeEvent?: { didCrash?: boolean } }) => {
    reportRendererGone({ pluginId, version, slot, surface, didCrash: !!e.nativeEvent?.didCrash });
    initSent.current = false;
    if (rendererLives >= MAX_RENDERER_RESTARTS) {
      setError(true);
      return;
    }
    setRendererDead(true);
  };

  if (!accessToken) return null;

  if (error) {
    if (slotHidesErrors(slot)) return null;
    return (
      <View style={styles.error} onLayout={handleLayout}>
        <Text style={{ color: theme.textMuted, fontSize: 12 }}>
          {t("admin.plugin.frontLoadError", "Failed to load plugin")}
        </Text>
      </View>
    );
  }

  if (!html) {
    return (
      <View style={[styles.loading, { height, width: "100%" }]} onLayout={handleLayout}>
        <ActivityIndicator size="small" color={theme.accent} />
      </View>
    );
  }

  // A dead engine's view is let go at once (Android forbids using it again);
  // its box keeps the height until a fresh one starts.
  if (rendererDead) return <View style={{ height, width: "100%" }} onLayout={handleLayout} />;

  return (
    <View style={{ height, width: "100%", overflow: "hidden" }} onLayout={handleLayout} focusable={focusable}>
      <WebView<object>
        key={rendererLives}
        ref={webviewRef}
        originWhitelist={["*"]}
        source={{ html, baseUrl: serverUrl }}
        onMessage={handleMessage}
        javaScriptEnabled
        domStorageEnabled={false}
        scrollEnabled={false}
        showsHorizontalScrollIndicator={false}
        showsVerticalScrollIndicator={false}
        // Hardware layer + GPU process so WebGL contexts (three.js / Babylon
        // / canvas 3D) actually have a backing renderer. Without these
        // Android falls back to software rendering and the canvas is silently
        // empty - the weather plugin's 3D background was a black void.
        androidLayerType="hardware"
        // Required so https://api.open-meteo.com fetches resolve over the
        // app's https origin (mixed-content default = NEVER_ALLOW).
        mixedContentMode="always"
        // Required for animated content + plays-inline media inside the iframe.
        mediaPlaybackRequiresUserAction={false}
        allowsInlineMediaPlayback
        style={{ backgroundColor: "transparent", flex: 1 }}
        focusable={focusable}
        // Prevent the WebView from navigating away if a plugin link is clicked
        // - the host's own router is the only allowed navigation surface.
        onShouldStartLoadWithRequest={(req) => {
          if (req.url === "about:blank" || req.url.startsWith("about:")) return true;
          if (req.url.startsWith(`${serverUrl}/api/v1/plugins/`)) return true;
          return false;
        }}
        onError={() => setError(true)}
        onHttpError={() => setError(true)}
        onRenderProcessGone={onRenderProcessGone}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  error: {
    paddingVertical: 8,
    paddingHorizontal: 16,
  },
  loading: {
    alignItems: "center",
    justifyContent: "center",
  },
});
