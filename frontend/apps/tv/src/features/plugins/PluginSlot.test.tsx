import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, waitFor, act } from "@testing-library/react";
import React from "react";

// --- React Native mock -----------------------------------------------------------------
// View fires onLayout synchronously on mount (height > 0) so PluginWebView's
// "inViewport" gate opens without needing a real layout pass.
vi.mock("react-native", () => ({
  View: React.forwardRef(({ children, onLayout, collapsable: _c, ...p }: any, ref: any) => {
    React.useImperativeHandle(ref, () => ({
      measureInWindow: (cb: (x: number, y: number, w: number, h: number) => void) => cb(0, remote.boxY, 1200, 100),
    }));
    React.useEffect(() => {
      onLayout?.({ nativeEvent: { layout: { height: 100 } } });
    }, [onLayout]);
    return React.createElement("div", p, children);
  }),
  Text: ({ children, ...p }: any) => React.createElement("span", p, children),
  ActivityIndicator: (p: any) => React.createElement("div", { "data-testid": "loading", ...p }),
  StyleSheet: { create: (s: any) => s },
  // 1080p panel at the TV's density: the host reports it so a plugin can size
  // itself as a fraction of the screen instead of guessing.
  useWindowDimensions: () => ({ width: 1200, height: 675 }),
  InteractionManager: {
    runAfterInteractions: (cb: () => void) => {
      cb();
      return { cancel: () => {} };
    },
  },
  Platform: { OS: "android", select: (o: any) => o.android },
  useTVEventHandler: (handler: (evt: { eventType: string; eventKeyAction?: number }) => void) => {
    remote.handlers.add(handler);
  },
  // The box a widget with controls is driven through: its props are kept so a
  // test can focus it, press OK on it and read where its arrows point.
  Pressable: React.forwardRef(({ children, onLayout, ...p }: any, _ref: any) => {
    remote.box = p;
    React.useEffect(() => {
      onLayout?.({ nativeEvent: { layout: { height: 100 } } });
    }, [onLayout]);
    return React.createElement("div", { "data-testid": "remote-box", style: p.style }, children);
  }),
  findNodeHandle: () => 42,
}));
// Every handler the component registered, and where its box sits on screen.
const remote = vi.hoisted(() => ({
  handlers: new Set<(evt: { eventType: string; eventKeyAction?: number }) => void>(),
  boxY: 200,
  box: {} as Record<string, any>,
  press: (eventType: string, eventKeyAction?: number) => remote.handlers.forEach((h) => h({ eventType, eventKeyAction })),
}));

// --- react-native-webview mock -----------------------------------------------------------
// Captures the last onMessage handler + exposes an injectJavaScript spy via
// useImperativeHandle so the test can simulate the WebView->host and
// host->WebView directions of the bridge without a real WebView. Also
// captures the props the WebView was given.
const injectJavaScriptMock = vi.fn();
let capturedOnMessage: ((e: { nativeEvent: { data: string } }) => void) | null = null;
let capturedProps: Record<string, unknown> = {};
let webviewMounts = 0;
vi.mock("react-native-webview", () => ({
  WebView: React.forwardRef((props: any, ref: any) => {
    capturedOnMessage = props.onMessage;
    capturedProps = props;
    React.useEffect(() => { webviewMounts++; }, []);
    React.useImperativeHandle(ref, () => ({ injectJavaScript: injectJavaScriptMock }));
    return React.createElement("div", { "data-testid": "plugin-webview" });
  }),
}));

// --- expo-router ------------------------------------------------------------------------
// Bundle disk cache, shared with the phone: a miss unless a test primes it.
vi.mock("expo-file-system/legacy", () => ({
  cacheDirectory: "file:///cache/",
  getInfoAsync: vi.fn().mockResolvedValue({ exists: false }),
  readAsStringAsync: vi.fn().mockResolvedValue(""),
  makeDirectoryAsync: vi.fn().mockResolvedValue(undefined),
  writeAsStringAsync: vi.fn().mockResolvedValue(undefined),
}));

vi.mock("expo-router", () => ({
  router: { push: vi.fn() },
  useFocusEffect: (effect: () => void | (() => void)) => focusEffects.push(effect),
}));
const focusEffects = vi.hoisted(() => [] as Array<() => void | (() => void)>);

// --- i18next ------------------------------------------------------------------------------
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string, fallback?: string) => fallback ?? key, i18n: { language: "en" } }),
}));

// --- ThemeProvider --------------------------------------------------------------------
vi.mock("../../providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { bg: "#000", text: "#fff", textMuted: "#888", accent: "#f00" } }),
}));

// --- useServerUrl -----------------------------------------------------------------------
vi.mock("../../hooks/useServerUrl", () => ({
  useServerUrl: () => "http://srv.test",
}));

// --- @evey/store --------------------------------------------------------------------------
vi.mock("@evey/store", () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
  useAuthStore: (sel: (s: Record<string, unknown>) => unknown) => sel({ accessToken: "USER-ACCESS-TOKEN" }),
}));

// --- @tanstack/react-query ----------------------------------------------------------------
const PLUGIN_INFO = {
  id: "plg-test1",
  name: "Test Plugin",
  enabled: true,
  frontend: [{ slot: "home.section", src: "index.js" }],
  webRoot: ".",
  externalFetch: [] as string[],
};
const queryData = { current: { plugins: [PLUGIN_INFO] } as { plugins: typeof PLUGIN_INFO[] } };
vi.mock("@tanstack/react-query", () => ({
  useQuery: () => ({ data: queryData.current }),
}));

// --- @evey/api ------------------------------------------------------------------------------
const PLUGIN_BUNDLE = "console.log('hello from plugin');";
const eveyFetchMock = vi.fn();
const eveyFetchRawMock = vi.fn();
const issuePluginTokenMock = vi.fn();
vi.mock("@evey/api", () => ({
  eveyFetch: (...args: unknown[]) => eveyFetchMock(...args),
  eveyFetchRaw: (...args: unknown[]) => eveyFetchRawMock(...args),
  adminPluginServiceIssuePluginToken: (...args: unknown[]) => issuePluginTokenMock(...args),
}));

// -------------------------------------------------------------------------------------------
import { PluginSlot, usePluginSlotEntries, suggestedSlotHeight, tvPluginNavTarget, trappedDirections } from "./PluginSlot";
import { homeWidgetBudget } from "../../lib/tvLayout";
import { renderHook } from "@testing-library/react";

function dispatchToWebView(payload: unknown) {
  act(() => {
    capturedOnMessage?.({ nativeEvent: { data: JSON.stringify(payload) } });
  });
}

// The last message posted to the page - not just the last script: the frame
// hold injects its own, which can land after a reply.
function lastInjectedMessage(): Record<string, unknown> | undefined {
  for (const [script] of [...injectJavaScriptMock.mock.calls].reverse()) {
    const match = String(script).match(/^window\.postMessage\((.*), "\*"\); true;$/);
    if (match) return JSON.parse(match[1]);
  }
  return undefined;
}

// Every script injected into the page, in order.
function injectedScripts(): string[] {
  return injectJavaScriptMock.mock.calls.map(([script]) => String(script));
}

afterEach(() => {
  vi.useRealTimers();
});

beforeEach(() => {
  vi.clearAllMocks();
  focusEffects.length = 0;
  remote.handlers.clear();
  remote.box = {};
  remote.boxY = 200;
  capturedOnMessage = null;
  capturedProps = {};
  queryData.current = { plugins: [PLUGIN_INFO] };
  eveyFetchMock.mockResolvedValue({ values: {} });
  eveyFetchRawMock.mockResolvedValue({ ok: true, status: 200, text: async () => "{}" });
  issuePluginTokenMock.mockResolvedValue({ token: "PLUGIN-TOKEN" });
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue({ ok: true, text: async () => PLUGIN_BUNDLE }),
  );
});

// A widget starts once the remote has rested (BOOT_IDLE_MS in PluginSlot):
// the tests skip that wait.
function renderBooted(ui: React.ReactElement) {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const r = render(ui);
  act(() => vi.advanceTimersByTime(2500));
  return r;
}

async function mountPluginWebView() {
  renderBooted(<PluginSlot name="home.section" pluginId="plg-test1" />);
  await waitFor(() => expect(capturedOnMessage).toBeTruthy());
}

describe("PluginSlot (TV)", () => {
  it("renders nothing when no plugin matches the slot", () => {
    const { container } = render(<PluginSlot name="no.such.slot" />);
    expect(container.innerHTML).toBe("");
  });

  it("starts the widget only once the remote has rested, each key restarting the wait", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { container } = render(<PluginSlot name="home.section" pluginId="plg-test1" />);
    const webview = () => container.querySelector('[data-testid="plugin-webview"]');
    // Its box is there from the start, at the slot's height: nothing jumps.
    expect((container.firstElementChild as HTMLElement).style.height).toBe(`${homeWidgetBudget(675)}px`);
    act(() => vi.advanceTimersByTime(2000));
    act(() => remote.press("right"));
    // The quiet period after the key (one act each: React runs the effects
    // between them, as it would between real frames), then the boot wait.
    act(() => vi.advanceTimersByTime(1300));
    act(() => vi.advanceTimersByTime(2000));
    expect(webview()).toBeNull();
    act(() => vi.advanceTimersByTime(600));
    await waitFor(() => expect(webview()).not.toBeNull());
  });

  it("holds the widget's animation frames while the remote is in use, and releases them once it is quiet", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      await mountPluginWebView();
      const holds = () =>
        injectJavaScriptMock.mock.calls.map((c) => String(c[0])).filter((js) => js.includes("__eveyHoldFrames"));
      act(() => remote.press("right"));
      expect(holds().at(-1)).toContain("__eveyHoldFrames(true)");
      // Each key restarts the quiet period, long enough to span a browsing pause.
      act(() => vi.advanceTimersByTime(4000));
      act(() => remote.press("right"));
      act(() => vi.advanceTimersByTime(4000));
      expect(holds().at(-1)).toContain("__eveyHoldFrames(true)");
      act(() => vi.advanceTimersByTime(1100));
      expect(holds().at(-1)).toContain("__eveyHoldFrames(false)");
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps the widget the remote is in moving while the remote is in use", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      await mountPluginWebView();
      const holds = () =>
        injectJavaScriptMock.mock.calls.map((c) => String(c[0])).filter((js) => js.includes("__eveyHoldFrames"));
      act(() => remote.box.onFocus());
      act(() => remote.press("right"));
      expect(holds().at(-1)).toContain("__eveyHoldFrames(false)");
      act(() => remote.box.onBlur());
      act(() => remote.press("down"));
      expect(holds().at(-1)).toContain("__eveyHoldFrames(true)");
    } finally {
      vi.useRealTimers();
    }
  });

  it("takes the WebView out of the drawing once the page scrolled it off screen, and brings it back on return", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const { container } = renderBooted(<PluginSlot name="home.section" pluginId="plg-test1" />);
      await waitFor(() => expect(container.querySelector('[data-testid="plugin-webview"]')).not.toBeNull());
      const webviewBox = () => container.querySelector('[data-testid="plugin-webview"]')!.closest("div[style]") as HTMLElement | null;
      // The focus went down a row: the page scrolled the widget above the screen.
      remote.boxY = -150;
      act(() => remote.press("down"));
      act(() => vi.advanceTimersByTime(400));
      const outer = container.firstElementChild as HTMLElement;
      expect(outer.style.height).toBe("100px");
      expect((outer.firstElementChild as HTMLElement).style.display).toBe("none");
      // Still mounted: it comes back as it was, no reload.
      expect(container.querySelector('[data-testid="plugin-webview"]')).not.toBeNull();
      remote.boxY = 200;
      act(() => remote.press("up"));
      act(() => vi.advanceTimersByTime(400));
      expect((outer.firstElementChild as HTMLElement).style.display).toBe("");
      expect(webviewBox()).not.toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps a display-only widget out of the D-pad's way and lets one with controls take the focus", async () => {
    await mountPluginWebView();
    expect(remote.box.focusable).toBe(false);
    dispatchToWebView({ type: "interactive", value: true, count: 1 });
    await waitFor(() => expect(remote.box.focusable).toBe(true));
    dispatchToWebView({ type: "interactive", value: false, count: 0 });
    await waitFor(() => expect(remote.box.focusable).toBe(false));
  });

  it("keeps every arrow for a page with several controls, none for a single one", () => {
    expect(trappedDirections(0, new Set())).toEqual([]);
    expect(trappedDirections(1, new Set())).toEqual([]);
    expect(trappedDirections(3, new Set())).toEqual(["left", "right", "up", "down"]);
    expect(trappedDirections(3, new Set(["up"] as const))).toEqual(["left", "right", "down"]);
  });

  it("waits for the entering key's release to tell the page where the remote came in, and keeps that key from it", async () => {
    await mountPluginWebView();
    dispatchToWebView({ type: "interactive", value: true, count: 3 });
    await waitFor(() => expect(remote.box.focusable).toBe(true));
    injectJavaScriptMock.mockClear();
    act(() => remote.box.onFocus());
    expect(injectedScripts().some((js) => js.includes("__eveyRemote.focus(true"))).toBe(false);
    act(() => remote.press("up", 1));
    await waitFor(() => expect(injectedScripts().some((js) => js.includes('__eveyRemote.focus(true, "up")'))).toBe(true));
    expect(injectedScripts().some((js) => js.includes("__eveyRemote.key("))).toBe(false);
  });

  it("hands the page each trapped arrow once, OK as Enter, and lets go of a direction the page left unused", async () => {
    await mountPluginWebView();
    dispatchToWebView({ type: "interactive", value: true, count: 3 });
    await waitFor(() => expect(remote.box.focusable).toBe(true));
    act(() => remote.box.onFocus());
    act(() => remote.press("up", 1));
    await waitFor(() => expect(remote.box.nextFocusUp).toBe(42));
    injectJavaScriptMock.mockClear();
    // A press seen down then up is one key; one seen on its release only, too.
    act(() => remote.press("right", 0));
    act(() => remote.press("right", 1));
    act(() => remote.press("left", 1));
    act(() => remote.box.onPress());
    const keys = injectedScripts().filter((js) => js.includes("__eveyRemote.key("));
    expect(keys).toEqual([
      'window.__eveyRemote && window.__eveyRemote.key("ArrowRight"); true;',
      'window.__eveyRemote && window.__eveyRemote.key("ArrowLeft"); true;',
      'window.__eveyRemote && window.__eveyRemote.key("Enter"); true;',
    ]);
    // The page left "up" unused: the next up leaves the widget.
    dispatchToWebView({ type: "remote-key", key: "ArrowUp", handled: false });
    await waitFor(() => expect(remote.box.nextFocusUp).toBeUndefined());
    expect(remote.box.nextFocusLeft).toBe(42);
    // A key the page used holds every direction again.
    dispatchToWebView({ type: "remote-key", key: "ArrowLeft", handled: true });
    await waitFor(() => expect(remote.box.nextFocusUp).toBe(42));
  });

  it("the page counts the controls the remote can reach, lands on the one nearest the way in, and plays the keys handed to it", async () => {
    await mountPluginWebView();
    const html = String((capturedProps.source as { html: string }).html);
    const script = html.match(/<script>(\(function\(\)\{\s*var rn = window\.ReactNativeWebView[\s\S]*?\}\)\(\);)<\/script>/)?.[1];
    expect(script).toBeTruthy();
    expect(html).toContain("[data-evey-remote-focus]{outline:3px solid");
    const posted: Array<Record<string, unknown>> = [];
    const doc = document.implementation.createHTMLDocument("plugin");
    // jsdom lays nothing out: an element is drawn unless marked, at the top it is given.
    const rects = vi.spyOn(HTMLElement.prototype, "getClientRects").mockImplementation(function (this: HTMLElement) {
      return (this.dataset.undrawn ? [] : [{}]) as unknown as DOMRectList;
    });
    const boxes = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const top = Number(this.dataset.top ?? 0);
      return { top, bottom: top + 40, left: 0, right: 100, width: 100, height: 40 } as DOMRect;
    });
    try {
      const fakeWindow: Record<string, any> = {
        ReactNativeWebView: { postMessage: (m: string) => posted.push(JSON.parse(m)) },
        getComputedStyle: (el: HTMLElement) => ({ visibility: el.dataset.invisible ? "hidden" : "visible" }),
      };
      new Function("window", "document", "MutationObserver", "setTimeout", "KeyboardEvent", script!)(fakeWindow, doc, MutationObserver, setTimeout, KeyboardEvent);
      const card = doc.createElement("button");
      card.dataset.top = "10";
      const hiddenCard = doc.createElement("button");
      hiddenCard.tabIndex = -1;
      const invisible = doc.createElement("button");
      invisible.dataset.invisible = "1";
      const undrawn = doc.createElement("button");
      undrawn.dataset.undrawn = "1";
      const cta = doc.createElement("button");
      cta.dataset.top = "300";
      let clicked = 0;
      cta.addEventListener("click", () => clicked++);
      doc.body.append(card, hiddenCard, invisible, undrawn, cta);
      doc.dispatchEvent(new Event("DOMContentLoaded"));
      // Only the card and the button count.
      expect(posted).toEqual([{ type: "interactive", value: true, count: 2 }]);

      // Up from below lands on the lowest control and rings it.
      fakeWindow.__eveyRemote.focus(true, "up");
      expect(doc.activeElement).toBe(cta);
      expect(cta.hasAttribute("data-evey-remote-focus")).toBe(true);

      // OK is the control's click; an arrow the page ignores comes back unused,
      // one the page takes comes back used.
      fakeWindow.__eveyRemote.key("Enter");
      expect(clicked).toBe(1);
      fakeWindow.__eveyRemote.key("ArrowDown");
      expect(posted.at(-1)).toEqual({ type: "remote-key", key: "ArrowDown", handled: false });
      doc.addEventListener("keydown", (e) => {
        if (e.key === "ArrowUp") {
          e.preventDefault();
          card.focus();
        }
      });
      fakeWindow.__eveyRemote.key("ArrowUp");
      expect(posted.at(-1)).toEqual({ type: "remote-key", key: "ArrowUp", handled: true });
      expect(card.hasAttribute("data-evey-remote-focus")).toBe(true);
      expect(cta.hasAttribute("data-evey-remote-focus")).toBe(false);

      // The remote gone, the ring goes and keys are ignored.
      fakeWindow.__eveyRemote.focus(false);
      expect(card.hasAttribute("data-evey-remote-focus")).toBe(false);
      const count = posted.length;
      fakeWindow.__eveyRemote.key("Enter");
      expect(posted.length).toBe(count);
    } finally {
      rects.mockRestore();
      boxes.mockRestore();
    }
  });

  it("sends a plugin's evey.navigate to a title's page and drops anything else", () => {
    expect(tvPluginNavTarget("/media/itm-42")).toBe("/media/itm-42");
    expect(tvPluginNavTarget("/library/lib-1")).toBeNull();
    expect(tvPluginNavTarget("/media/itm-42/../../settings")).toBeNull();
    expect(tvPluginNavTarget("//evil.example/media/x")).toBeNull();
    expect(tvPluginNavTarget("https://evil.example/media/x")).toBeNull();
  });

  it("opens the title a plugin navigates to", async () => {
    const { router } = await import("expo-router");
    await mountPluginWebView();
    dispatchToWebView({ type: "navigate", path: "/media/itm-42" });
    expect(router.push).toHaveBeenCalledWith("/media/itm-42");
    dispatchToWebView({ type: "navigate", path: "/settings" });
    expect(router.push).toHaveBeenCalledTimes(1);
  });

  it("the page's frame hold queues requestAnimationFrame callbacks and hands them back on release", async () => {
    await mountPluginWebView();
    const html = String((capturedProps.source as { html: string }).html);
    const script = html.match(/<script>(\(function\(\)\{\s*var raf[\s\S]*?\}\)\(\);)<\/script>/)?.[1];
    expect(script).toBeTruthy();
    const ran: string[] = [];
    const fakeWindow: Record<string, any> = {
      requestAnimationFrame: (cb: () => void) => {
        cb();
        return 1;
      },
    };
    new Function("window", script!)(fakeWindow);
    fakeWindow.requestAnimationFrame(() => ran.push("free"));
    fakeWindow.__eveyHoldFrames(true);
    fakeWindow.requestAnimationFrame(() => ran.push("held"));
    expect(ran).toEqual(["free"]);
    fakeWindow.__eveyHoldFrames(false);
    expect(ran).toEqual(["free", "held"]);
  });

  it("the page's frame hold pauses CSS animations and the page's Web Animations, and plays only those again on release", async () => {
    await mountPluginWebView();
    const html = String((capturedProps.source as { html: string }).html);
    const script = html.match(/<script>(\(function\(\)\{\s*var raf[\s\S]*?\}\)\(\);)<\/script>/)?.[1];
    expect(script).toBeTruthy();
    class FakeCssAnimation {
      playState = "running";
      pause = vi.fn();
      play = vi.fn();
    }
    const web = { playState: "running", pause: vi.fn(), play: vi.fn() };
    const stopped = { playState: "paused", pause: vi.fn(), play: vi.fn() };
    const css = new FakeCssAnimation();
    const doc = document.implementation.createHTMLDocument("plugin");
    (doc as unknown as { getAnimations: () => unknown[] }).getAnimations = () => [web, stopped, css];
    const fakeWindow: Record<string, any> = { requestAnimationFrame: () => 1 };
    new Function("window", "document", "CSSAnimation", "CSSTransition", script!)(fakeWindow, doc, FakeCssAnimation, undefined);
    const pausing = () => Array.from(doc.querySelectorAll("style")).filter((el) => el.textContent?.includes("animation-play-state:paused"));
    fakeWindow.__eveyHoldFrames(true);
    expect(pausing()).toHaveLength(1);
    expect(web.pause).toHaveBeenCalledTimes(1);
    expect(stopped.pause).not.toHaveBeenCalled();
    expect(css.pause).not.toHaveBeenCalled();
    // A second hold changes nothing.
    fakeWindow.__eveyHoldFrames(true);
    expect(pausing()).toHaveLength(1);
    fakeWindow.__eveyHoldFrames(false);
    expect(pausing()).toHaveLength(0);
    expect(web.play).toHaveBeenCalledTimes(1);
    expect(stopped.play).not.toHaveBeenCalled();
    expect(css.play).not.toHaveBeenCalled();
  });

  it("hides the WebView, frames held, while its screen is not shown (the player above it), without unmounting it", async () => {
    const { container } = renderBooted(<PluginSlot name="home.section" pluginId="plg-test1" />);
    await waitFor(() => expect(container.querySelector('[data-testid="plugin-webview"]')).not.toBeNull());
    const effect = focusEffects.at(-1)!;
    let blur: void | (() => void);
    act(() => {
      blur = effect();
    });
    act(() => {
      (blur as () => void)();
    });
    const outer = container.firstElementChild as HTMLElement;
    // Kept alive: no bundle reload and no WebGL boot on the way back.
    expect(container.querySelector('[data-testid="plugin-webview"]')).not.toBeNull();
    expect((outer.firstElementChild as HTMLElement).style.display).toBe("none");
    // The box keeps its height: the page under it does not jump.
    expect(outer.style.height).toBe("100px");
    const holds = injectJavaScriptMock.mock.calls.map((c) => String(c[0])).filter((js) => js.includes("__eveyHoldFrames"));
    expect(holds.at(-1)).toContain("__eveyHoldFrames(true)");
    act(() => {
      effect();
    });
    expect((outer.firstElementChild as HTMLElement).style.display).toBe("");
  });

  it("lets the WebView go once its screen stayed covered for long, and starts it again when the screen is back", async () => {
    const { container } = renderBooted(<PluginSlot name="home.section" pluginId="plg-test1" />);
    await waitFor(() => expect(container.querySelector('[data-testid="plugin-webview"]')).not.toBeNull());
    const effect = focusEffects.at(-1)!;
    let blur: void | (() => void);
    act(() => { blur = effect(); });
    act(() => { (blur as () => void)(); });
    // A short look elsewhere keeps it.
    act(() => vi.advanceTimersByTime(45_000));
    expect(container.querySelector('[data-testid="plugin-webview"]')).not.toBeNull();
    // A film does not: the engine is let go, the box keeps the page's height.
    act(() => vi.advanceTimersByTime(20_000));
    expect(container.querySelector('[data-testid="plugin-webview"]')).toBeNull();
    expect((container.firstElementChild as HTMLElement).style.height).toBe("100px");
    // Not started again while still covered.
    act(() => vi.advanceTimersByTime(10_000));
    expect(container.querySelector('[data-testid="plugin-webview"]')).toBeNull();
    // Back on screen: started again once the remote rests.
    act(() => { focusEffects.at(-1)!(); });
    act(() => vi.advanceTimersByTime(2500));
    await waitFor(() => expect(container.querySelector('[data-testid="plugin-webview"]')).not.toBeNull());
  });

  // The page's engine killed for memory: reported, and replaced by a fresh one
  // a bounded number of times, never booted while the widget is hidden.
  it("replaces a WebView whose engine died, reports it, and gives up after the second time", async () => {
    const before = webviewMounts;
    const { container } = renderBooted(<PluginSlot name="home.section" pluginId="plg-test1" />);
    await waitFor(() => expect(container.querySelector('[data-testid="plugin-webview"]')).not.toBeNull());
    // The first WebView is in the page before its mount is counted: the count
    // read too early would take that mount for a replacement.
    await waitFor(() => expect(webviewMounts).toBe(before + 1));
    const die = () => act(() => {
      (capturedProps.onRenderProcessGone as (e: unknown) => void)({ nativeEvent: { didCrash: false } });
    });
    const mounts = webviewMounts;
    die();
    expect(webviewMounts).toBe(mounts + 1);
    expect(eveyFetchMock).toHaveBeenCalledWith(expect.objectContaining({
      url: "/api/v1/plugins/plg-test1/client-report",
      data: expect.objectContaining({ kind: "renderer_gone", surface: "tv", didCrash: false }),
    }));
    die();
    expect(webviewMounts).toBe(mounts + 2);
    die();
    expect(webviewMounts).toBe(mounts + 2);
    expect(container.querySelector('[data-testid="plugin-webview"]')).toBeNull();
  });

  it("waits for its screen to be shown again before starting a fresh engine", async () => {
    const { container } = renderBooted(<PluginSlot name="home.section" pluginId="plg-test1" />);
    await waitFor(() => expect(container.querySelector('[data-testid="plugin-webview"]')).not.toBeNull());
    const effect = focusEffects.at(-1)!;
    let blur: void | (() => void);
    act(() => { blur = effect(); });
    act(() => { (blur as () => void)(); });
    const mounts = webviewMounts;
    act(() => {
      (capturedProps.onRenderProcessGone as (e: unknown) => void)({ nativeEvent: { didCrash: false } });
    });
    expect(container.querySelector('[data-testid="plugin-webview"]')).toBeNull();
    expect(webviewMounts).toBe(mounts);
    act(() => { effect(); });
    act(() => vi.advanceTimersByTime(400));
    await waitFor(() => expect(webviewMounts).toBe(mounts + 1));
  });

  it("keeps the WebView itself out of the D-pad focus order, the box around it takes the focus", async () => {
    await mountPluginWebView();
    expect(capturedProps.focusable).toBe(false);
  });

  it("sends the init payload once the plugin signals ready", async () => {
    await mountPluginWebView();
    dispatchToWebView({ type: "ready" });

    await waitFor(() => {
      const msg = lastInjectedMessage() as { type?: string };
      expect(msg?.type).toBe("init");
    });
  });

  it("names the surface and recommends a banner height for a home section", async () => {
    await mountPluginWebView();
    dispatchToWebView({ type: "ready" });

    await waitFor(() => {
      const msg = lastInjectedMessage() as { surface?: string; viewportHeight?: number; suggestedHeight?: number };
      expect(msg?.surface).toBe("tv");
      expect(msg?.suggestedHeight).toBeGreaterThan(0);
      expect(msg?.suggestedHeight).toBe(homeWidgetBudget(msg?.viewportHeight ?? 0));
    });
  });

  it("recommends what the home has left under one whole poster row, for home.section only", () => {
    expect(suggestedSlotHeight("home.section", 675)).toBe(homeWidgetBudget(675));
    expect(homeWidgetBudget(675)).toBeGreaterThanOrEqual(170); // a 1080p panel keeps a real banner
    expect(homeWidgetBudget(540)).toBe(160); // a 540dp panel bottoms out at the floor
    expect(suggestedSlotHeight("settings.user.appearance", 675)).toBeUndefined();
  });

  // A plugin with nothing to show (the librarian on a clean shelf) says
  // resize(0); the slot must vanish rather than keep its opening height.
  it("collapses the slot on resize(0) and clamps positive heights to 60-800", async () => {
    await mountPluginWebView();
    // The View mock is a div, so the host's numeric height lands in the DOM as "60px".
    const slotHeight = () => {
      const webview = document.querySelector('[data-testid="plugin-webview"]');
      return parseFloat((webview?.parentElement as HTMLElement | null)?.style.height ?? "NaN");
    };
    dispatchToWebView({ type: "resize", height: 0 });
    await waitFor(() => expect(slotHeight()).toBe(0));
    dispatchToWebView({ type: "resize", height: 5 });
    await waitFor(() => expect(slotHeight()).toBe(60));
    dispatchToWebView({ type: "resize", height: -1 });
    expect(slotHeight()).toBe(60);
  });
});

describe("PluginSlot media.poster bridge (TV)", () => {
  it("fetches the media poster with the user's session token (not the plugin token) and returns a data URL", async () => {
    const fetchMock = vi.fn().mockImplementation(async (url: string) => {
      if (String(url).includes("/artwork/poster")) {
        return {
          ok: true,
          status: 200,
          blob: async () => new Blob([new Uint8Array([0xff, 0xd8, 0xff, 0x01])], { type: "image/jpeg" }),
        };
      }
      return { ok: true, text: async () => PLUGIN_BUNDLE };
    });
    vi.stubGlobal("fetch", fetchMock);

    await mountPluginWebView();
    dispatchToWebView({ type: "rpc", id: 9, method: "media.poster", args: { id: "mi-1" } });

    await waitFor(() => {
      const msg = lastInjectedMessage() as { type?: string; id?: number; ok?: boolean; data?: string };
      expect(msg?.type).toBe("rpc-result");
      expect(msg?.id).toBe(9);
      expect(msg?.ok).toBe(true);
      expect(msg?.data).toMatch(/^data:image\/jpeg;base64,/);
    });

    const posterCall = fetchMock.mock.calls.find(([url]) => String(url).includes("/artwork/poster"));
    expect(posterCall, "poster endpoint should have been called").toBeTruthy();
    const [url, init] = posterCall!;
    // The server resizes it: the full-size original never crosses the bridge.
    expect(url).toContain("/api/v1/media/mi-1/artwork/poster?w=342");
    expect((init as RequestInit).headers).toEqual({ Accept: "image/webp,image/*;q=0.8", Authorization: "Bearer USER-ACCESS-TOKEN" });
  });
});

describe("PluginSlot assets.read bridge (TV)", () => {
  it("fetches the plugin's own asset with the plugin token and returns a data URL", async () => {
    eveyFetchRawMock.mockImplementation(async (req: { url: string }) => {
      if (req.url.includes("/assets/") && req.url.includes("icon")) {
        return {
          ok: true,
          status: 200,
          blob: async () => new Blob([new Uint8Array([0xff, 0xd8, 0xff, 0x01])], { type: "image/jpeg" }),
        };
      }
      return { ok: true, status: 200, text: async () => "{}" };
    });

    await mountPluginWebView();
    dispatchToWebView({ type: "rpc", id: 7, method: "assets.read", args: { path: "icon.jpg" } });

    await waitFor(() => {
      const msg = lastInjectedMessage() as { type?: string; id?: number; ok?: boolean; data?: string };
      expect(msg?.type).toBe("rpc-result");
      expect(msg?.id).toBe(7);
      expect(msg?.ok).toBe(true);
      expect(msg?.data).toMatch(/^data:image\/jpeg;base64,/);
    });

    const assetCall = eveyFetchRawMock.mock.calls.find(([r]) => (r as { url: string }).url.includes("icon.jpg"));
    expect(assetCall, "asset endpoint should have been called").toBeTruthy();
    const req = assetCall![0] as { url: string; authToken: string };
    expect(req.url).toContain("/api/v1/plugins/plg-test1/assets/icon.jpg");
    expect(req.authToken).toBe("PLUGIN-TOKEN");
  });

  it("rejects a path-traversal asset request before any fetch", async () => {
    await mountPluginWebView();
    dispatchToWebView({ type: "rpc", id: 8, method: "assets.read", args: { path: "../../etc/passwd" } });

    await waitFor(() => {
      const msg = lastInjectedMessage() as { type?: string; id?: number; ok?: boolean };
      expect(msg?.type).toBe("rpc-result");
      expect(msg?.id).toBe(8);
      expect(msg?.ok).toBe(false);
    });

    const traversalCall = eveyFetchRawMock.mock.calls.find(([r]) => (r as { url: string }).url.includes("etc/passwd"));
    expect(traversalCall).toBeFalsy();
  });
});

describe("usePluginSlotEntries (TV)", () => {
  it("lists only the plugins mounting a module in the requested slot, stripping webRoot from the entry path", () => {
    queryData.current = {
      plugins: [
        PLUGIN_INFO,
        {
          id: "plg-weather",
          name: "Weather",
          enabled: true,
          frontend: [{ slot: "settings.user.appearance", src: "web/settings.js" }],
          webRoot: "web",
          externalFetch: [],
        },
      ],
    };
    const { result } = renderHook(() => usePluginSlotEntries("settings.user.appearance"));
    expect(result.current).toEqual([
      { pluginId: "plg-weather", name: "Weather", entryPath: "settings.js", externalFetch: [], hostPermissions: [] },
    ]);
  });

  it("excludes a disabled plugin even when it mounts the slot", () => {
    queryData.current = {
      plugins: [
        {
          id: "plg-disabled",
          name: "Disabled",
          enabled: false,
          frontend: [{ slot: "settings.user.appearance", src: "index.js" }],
          webRoot: ".",
          externalFetch: [],
        },
      ],
    };
    const { result } = renderHook(() => usePluginSlotEntries("settings.user.appearance"));
    expect(result.current).toEqual([]);
  });

  it("returns an empty list when no plugin mounts the slot", () => {
    const { result } = renderHook(() => usePluginSlotEntries("settings.user.appearance"));
    expect(result.current).toEqual([]);
  });
});

// The television downloaded every plugin bundle at each cold start (1.3 MB for
// the weather) where the phone kept it on disk; both use one cache now.
describe("PluginSlot bundle cache (TV)", () => {
  it("revalidates a bundle kept on disk with If-None-Match and stores the update", async () => {
    const cachePath = "file:///cache/evey-plugins/plg-test1_index.js";
    const FS = await import("expo-file-system/legacy");
    vi.mocked(FS.getInfoAsync).mockResolvedValue({ exists: true } as never);
    vi.mocked(FS.readAsStringAsync).mockImplementation(async (p: string) =>
      p === cachePath + ".etag" ? '"bundle-v0"' : "console.log('stale');",
    );
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      headers: new Headers({ etag: '"bundle-v1"' }),
      text: async () => PLUGIN_BUNDLE,
    });
    vi.stubGlobal("fetch", fetchMock);

    await mountPluginWebView();

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/plugins/plg-test1/assets/index.js"),
        expect.objectContaining({ headers: expect.objectContaining({ "If-None-Match": '"bundle-v0"' }) }),
      );
      expect(vi.mocked(FS.writeAsStringAsync)).toHaveBeenCalledWith(cachePath, PLUGIN_BUNDLE);
    });
  });
});
