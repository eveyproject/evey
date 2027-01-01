import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, waitFor, act, cleanup } from "@testing-library/react";
import { PluginIframe, suggestedSlotHeight, isAllowedNavPath } from "./PluginIframe";

const { navigateMock, toastMocks } = vi.hoisted(() => ({
  navigateMock: vi.fn(),
  toastMocks: {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
  },
}));

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => navigateMock,
}));

let mockToken: string | null = "USER-ACCESS-TOKEN";

vi.mock("@evey/store", () => ({
  toast: toastMocks,
  useAuthStore: (sel: (s: Record<string, unknown>) => unknown) =>
    sel({ accessToken: mockToken }),
}));

// front-bridge.ts BRIDGE_SCRIPT is inlined into the srcdoc and runs inside
// the sandboxed iframe - it cannot be exercised from jsdom tests. The source-
// origin guard (`e.source !== window.parent`) added in that script is a
// static code review and cannot be integration-tested here without a real
// browser environment.
vi.mock("./front-bridge", () => ({
  BRIDGE_SCRIPT: "/* bridge */",
}));

const eveyFetchMock = vi.fn();
const eveyFetchRawMock = vi.fn();
const issuePluginTokenMock = vi.fn();
vi.mock("@evey/api", () => ({
  eveyFetch: (...args: unknown[]) => eveyFetchMock(...args),
  eveyFetchRaw: (...args: unknown[]) => eveyFetchRawMock(...args),
  adminPluginServiceIssuePluginToken: (...args: unknown[]) => issuePluginTokenMock(...args),
}));

const PLUGIN_BUNDLE = "console.log('hello from plugin');";

beforeEach(() => {
  vi.clearAllMocks();
  navigateMock.mockClear();
  toastMocks.success.mockClear();
  toastMocks.error.mockClear();
  toastMocks.info.mockClear();
  mockToken = "USER-ACCESS-TOKEN";
  eveyFetchMock.mockResolvedValue({ values: {} });
  eveyFetchRawMock.mockResolvedValue({
    ok: true,
    status: 200,
    text: async () => PLUGIN_BUNDLE,
  });
  issuePluginTokenMock.mockResolvedValue({ token: "PLUGIN-TOKEN" });
});

describe("PluginIframe", () => {
  it("renders nothing when no access token", () => {
    mockToken = null;
    const { container } = render(
      <PluginIframe pluginId="plg-test1" src="index.js" />,
    );
    expect(container.innerHTML).toBe("");
  });

  it("fetches the plugin bundle via Bearer header (no token in URL)", async () => {
    render(<PluginIframe pluginId="plg-test1" src="index.js" />);
    await waitFor(() => {
      const calls = eveyFetchRawMock.mock.calls;
      const bundleCall = calls.find(([req]) => (req as { url: string }).url === "/api/v1/plugins/plg-test1/assets/index.js");
      expect(bundleCall, "bundle fetch was expected").toBeTruthy();
      expect((bundleCall![0] as { method: string }).method).toBe("GET");
      // The URL must never carry a ?token= query - eveyFetchRaw attaches the
      // user access token via the Authorization header automatically.
      expect((bundleCall![0] as { url: string }).url).not.toContain("token=");
      // cache: "no-cache" forces conditional revalidation (If-None-Match) even
      // on cache entries stored back when the server said immutable - a JS
      // fetch() is NOT reliably covered by the user's hard refresh, so without
      // this, browsers that cached a bundle pre-2026-07-22 would keep running
      // the stale plugin forever.
      expect((bundleCall![0] as { cache?: string }).cache).toBe("no-cache");
    });
  });

  // A red-team plugin (the former redteam-exfil fixture) attempted eight
  // browser-side exfiltration vectors and expected every one to render BLOCKED.
  // The containment is the sandbox attribute set here plus the policy the
  // server sends with /plugin-frame.html (default-src 'none', connect-src
  // from the manifest only, sandbox even top-level - plugin_frame_handler_test.go).
  // The plugin no longer runs in a srcdoc, so the APP's policy needs no
  // 'unsafe-inline' (audit 2026-10-02).
  it("frames the served page, sandboxed, with the manifest's hosts and no token", async () => {
    render(<PluginIframe pluginId="plg-test1" src="index.js" externalFetch={["api.example.com", "cdn.example.org"]} />);
    const iframe = (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
    expect(iframe.getAttribute("srcdoc")).toBeNull();
    expect(iframe.getAttribute("src")).toBe("/plugin-frame.html?connect=" + encodeURIComponent("api.example.com,cdn.example.org"));
    // allow-scripts and nothing else: no allow-same-origin (opaque origin, no
    // parent DOM read), no allow-top-navigation, no allow-popups.
    expect(iframe.getAttribute("sandbox")).toBe("allow-scripts");
  });

  it("asks for no network when the manifest allows none", async () => {
    render(<PluginIframe pluginId="plg-test1" src="index.js" />);
    const iframe = (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
    expect(iframe.getAttribute("src")).toBe("/plugin-frame.html");
  });

  it("posts the bridge, the frame budget, then the bundle when the frame page is ready, never a token", async () => {
    const iframe = await mountIframe();
    const post = vi.spyOn(iframe.contentWindow!, "postMessage");
    dispatchPluginMessage(iframe, { type: "evey-frame-shell" });
    expect(post).toHaveBeenCalledTimes(1);
    const msg = post.mock.calls[0][0] as { type: string; scripts: string[]; base: string; css: string };
    expect(msg.type).toBe("evey-frame-load");
    expect(msg.scripts).toHaveLength(3);
    // The budget measure goes in before the bundle, so it sees every frame the plugin asks for.
    expect(msg.scripts[1]).toContain("__eveyFramesHeld");
    expect(msg.scripts[2]).toBe(PLUGIN_BUNDLE);
    expect(msg.base).toMatch(/^https?:\/\/[^/]+\/api\/v1\/plugins\/plg-test1\/assets\/$/);
    expect(msg.css).toContain(":root");
    expect(JSON.stringify(msg)).not.toContain("USER-ACCESS-TOKEN");
  });

  it("hands the bundle to its own frame only", async () => {
    const iframe = await mountIframe();
    const post = vi.spyOn(iframe.contentWindow!, "postMessage");
    dispatchPluginMessage(iframe, { type: "evey-frame-shell" }, { source: window });
    expect(post).not.toHaveBeenCalled();
  });

  it("uses sandbox=allow-scripts", async () => {
    render(<PluginIframe pluginId="plg-test1" src="index.js" />);
    const iframe = await screen.findByTitle(/plg-test1/);
    expect(iframe).toHaveAttribute("sandbox", "allow-scripts");
  });

  it("shows error fallback when bundle fetch fails", async () => {
    eveyFetchRawMock.mockRejectedValueOnce(new Error("forbidden"));
    render(<PluginIframe pluginId="plg-test1" src="index.js" />);
    await waitFor(() => {
      expect(screen.queryByTitle(/plg-test1/)).toBeNull();
    });
  });

  it("keeps a running plugin when the refetch of a renewed token fails, and recovers from a failed first load", async () => {
    const view = <PluginIframe pluginId="plg-test1" src="index.js" />;
    const { rerender, unmount } = render(view);
    await screen.findByTitle(/plg-test1/);
    await waitFor(() => expect(eveyFetchRawMock).toHaveBeenCalledTimes(1));
    await act(async () => {});
    eveyFetchRawMock.mockRejectedValueOnce(new Error("offline"));
    mockToken = "RENEWED";
    rerender(<PluginIframe pluginId="plg-test1" src="index.js" />);
    await waitFor(() => expect(eveyFetchRawMock).toHaveBeenCalledTimes(2));
    await act(async () => {});
    expect(screen.getByTitle(/plg-test1/)).toBeInTheDocument();
    unmount();

    eveyFetchRawMock.mockRejectedValueOnce(new Error("offline"));
    const second = render(<PluginIframe pluginId="plg-test1" src="index.js" />);
    await waitFor(() => expect(eveyFetchRawMock).toHaveBeenCalledTimes(3));
    await waitFor(() => expect(screen.queryByTitle(/plg-test1/)).toBeNull());
    mockToken = "RENEWED-AGAIN";
    second.rerender(<PluginIframe pluginId="plg-test1" src="index.js" />);
    await screen.findByTitle(/plg-test1/);
  });

  it("renders nothing when pluginId has an HTML-special character (defense-in-depth)", async () => {
    // pluginId is server-issued (`plg-<24 hex>`), but a malformed value
    // - typo, manipulated state, future bug - must never be interpolated
    // into the srcdoc HTML. The boundary check returns an empty srcdoc;
    // the component renders nothing.
    render(<PluginIframe pluginId={'plg-foo"><script>1</script>'} src="index.js" />);
    // No iframe titled with the bad id appears.
    await waitFor(() => {
      expect(screen.queryByTitle(/plg-foo/)).toBeNull();
    });
  });

  it("renders nothing when pluginId is missing the plg- prefix (defense-in-depth)", async () => {
    render(<PluginIframe pluginId="weather" src="index.js" />);
    await waitFor(() => {
      expect(screen.queryByTitle(/weather/)).toBeNull();
    });
  });
});

// ── handleMessage end-to-end ────────────────────────────────────────────────
//
// We dispatch a real MessageEvent and override the read-only `source` and
// `origin` properties to spoof the iframe's contentWindow. That's the only
// way to satisfy the strict source/origin checks the host applies.

async function mountIframe(externalFetch?: string[]) {
  render(<PluginIframe pluginId="plg-test1" slot="home.section" src="index.js" externalFetch={externalFetch} />);
  const iframe = (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
  // jsdom assigns iframe.contentWindow lazily; nudge it.
  if (!iframe.contentWindow) {
    Object.defineProperty(iframe, "contentWindow", {
      value: { postMessage: vi.fn() },
      configurable: true,
    });
  }
  return iframe;
}

function dispatchPluginMessage(iframe: HTMLIFrameElement, payload: unknown, opts?: { origin?: string; source?: Window | null }) {
  const evt = new MessageEvent("message", {
    data: payload,
    origin: opts?.origin ?? "null",
  });
  Object.defineProperty(evt, "source", {
    value: opts?.source === undefined ? iframe.contentWindow : opts.source,
  });
  act(() => {
    window.dispatchEvent(evt);
  });
}

describe("PluginIframe handleMessage", () => {
  it("invokes navigate() on whitelisted path", async () => {
    const iframe = await mountIframe();
    dispatchPluginMessage(iframe, { type: "navigate", path: "/library/movies" });
    expect(navigateMock).toHaveBeenCalledWith({ to: "/library/movies" });
  });

  it("ignores navigate() on forbidden path", async () => {
    const iframe = await mountIframe();
    dispatchPluginMessage(iframe, { type: "navigate", path: "/admin/users" });
    expect(navigateMock).not.toHaveBeenCalled();
  });

  it("ignores navigate() on protocol-relative URL", async () => {
    const iframe = await mountIframe();
    dispatchPluginMessage(iframe, { type: "navigate", path: "//evil.com/library" });
    expect(navigateMock).not.toHaveBeenCalled();
  });

  it("rejects messages from a foreign source (other window)", async () => {
    const iframe = await mountIframe();
    dispatchPluginMessage(iframe, { type: "navigate", path: "/library" }, { source: null });
    expect(navigateMock).not.toHaveBeenCalled();
  });

  it("rejects messages from a foreign origin", async () => {
    const iframe = await mountIframe();
    dispatchPluginMessage(iframe, { type: "navigate", path: "/library" }, { origin: "https://evil.com" });
    expect(navigateMock).not.toHaveBeenCalled();
  });

  it("clamps a giant resize request to 800px", async () => {
    const iframe = await mountIframe();
    dispatchPluginMessage(iframe, { type: "resize", height: 99999 });
    await waitFor(() => {
      expect(iframe.style.height).toBe("800px");
    });
  });

  it("opens a home section at the height the host recommends, before any resize", async () => {
    const iframe = await mountIframe();
    expect(iframe.style.height).toBe(`${suggestedSlotHeight("home.section", window.innerWidth)}px`);
  });

  it("recommends a banner height for home.section only, by viewport width", () => {
    expect(suggestedSlotHeight("home.section", 360)).toBe(216);
    expect(suggestedSlotHeight("home.section", 600)).toBe(248);
    expect(suggestedSlotHeight("home.section", 1280)).toBe(280);
    expect(suggestedSlotHeight("settings.user.appearance", 1280)).toBeUndefined();
  });

  it("clamps a tiny resize request to 50px", async () => {
    const iframe = await mountIframe();
    dispatchPluginMessage(iframe, { type: "resize", height: 5 });
    await waitFor(() => {
      expect(iframe.style.height).toBe("50px");
    });
  });

  // A plugin with nothing to show (the librarian on a clean shelf) says
  // resize(0); the slot must vanish rather than keep its opening height.
  it("collapses the slot on resize(0), and ignores a negative height", async () => {
    const iframe = await mountIframe();
    dispatchPluginMessage(iframe, { type: "resize", height: 0 });
    await waitFor(() => {
      expect(iframe.style.height).toBe("0px");
    });
    dispatchPluginMessage(iframe, { type: "resize", height: -1 });
    expect(iframe.style.height).toBe("0px");
  });

  it("truncates toast messages to 200 chars", async () => {
    const iframe = await mountIframe();
    const long = "x".repeat(500);
    dispatchPluginMessage(iframe, { type: "toast", level: "info", message: long });
    expect(toastMocks.info).toHaveBeenCalledTimes(1);
    const arg = toastMocks.info.mock.calls[0][0];
    expect(arg).toHaveLength(200);
  });

  it("rate-limits toasts past 3 per second", async () => {
    const iframe = await mountIframe();
    for (let i = 0; i < 10; i++) {
      dispatchPluginMessage(iframe, { type: "toast", level: "info", message: `msg-${i}` });
    }
    // 3 within the window, 7 dropped silently.
    expect(toastMocks.info).toHaveBeenCalledTimes(3);
  });

  it("allows new toasts after the rate-limit window slides", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const iframe = await mountIframe();
    for (let i = 0; i < 3; i++) {
      dispatchPluginMessage(iframe, { type: "toast", level: "info", message: `m-${i}` });
    }
    expect(toastMocks.info).toHaveBeenCalledTimes(3);
    // 4th rejected immediately
    dispatchPluginMessage(iframe, { type: "toast", level: "info", message: "m-blocked" });
    expect(toastMocks.info).toHaveBeenCalledTimes(3);
    // After the window slides, a new toast is accepted again.
    vi.advanceTimersByTime(1100);
    dispatchPluginMessage(iframe, { type: "toast", level: "info", message: "m-after" });
    expect(toastMocks.info).toHaveBeenCalledTimes(4);
    vi.useRealTimers();
  });
});

describe("isAllowedNavPath", () => {
  it("allows whitelisted top-level paths", () => {
    expect(isAllowedNavPath("/home")).toBe(true);
    expect(isAllowedNavPath("/library")).toBe(true);
    expect(isAllowedNavPath("/library/movies")).toBe(true);
    expect(isAllowedNavPath("/media/123")).toBe(true);
    expect(isAllowedNavPath("/player/abc")).toBe(true);
    expect(isAllowedNavPath("/settings/appearance")).toBe(true);
    expect(isAllowedNavPath("/search?q=foo")).toBe(true);
  });

  it("blocks sensitive areas", () => {
    expect(isAllowedNavPath("/admin")).toBe(false);
    expect(isAllowedNavPath("/admin/users")).toBe(false);
    expect(isAllowedNavPath("/auth/login")).toBe(false);
    expect(isAllowedNavPath("/setup")).toBe(false);
    expect(isAllowedNavPath("/profile/security")).toBe(false);
    expect(isAllowedNavPath("/profile/security/password")).toBe(false);
  });

  it("blocks protocol-relative and absolute URLs", () => {
    expect(isAllowedNavPath("//evil.com")).toBe(false);
    expect(isAllowedNavPath("//evil.com/library")).toBe(false);
    expect(isAllowedNavPath("https://evil.com/library")).toBe(false);
    expect(isAllowedNavPath("http://evil.com")).toBe(false);
  });

  it("blocks javascript: and data: schemes", () => {
    expect(isAllowedNavPath("javascript:alert(1)")).toBe(false);
    expect(isAllowedNavPath("data:text/html,<script>")).toBe(false);
  });

  it("blocks paths that share a prefix but are not whitelisted", () => {
    // "/homepage" must NOT match "/home" - only exact, "/home/", or "/home?"
    expect(isAllowedNavPath("/homepage")).toBe(false);
    expect(isAllowedNavPath("/librarypriv")).toBe(false);
  });

  it("rejects empty, relative, or oversized paths", () => {
    expect(isAllowedNavPath("")).toBe(false);
    expect(isAllowedNavPath("home")).toBe(false);
    expect(isAllowedNavPath("../admin")).toBe(false);
    expect(isAllowedNavPath("/" + "library/" + "x".repeat(3000))).toBe(false);
  });
});

describe("PluginIframe assets.read bridge", () => {
  // Routes an rpc("assets.read") to the plugin's OWN asset endpoint and hands
  // the bytes back as a data: URL. This is the path the weather-v2 plugin uses
  // to display the sun image its backend downloaded at runtime.
  function assetAwareFetch() {
    eveyFetchRawMock.mockImplementation(async (req: { url: string }) => {
      if (req.url.includes("/assets/") && req.url.includes("sun-live")) {
        return {
          ok: true,
          status: 200,
          blob: async () => new Blob([new Uint8Array([0xff, 0xd8, 0xff, 0x01])], { type: "image/jpeg" }),
        };
      }
      return { ok: true, status: 200, text: async () => PLUGIN_BUNDLE };
    });
  }

  // jsdom gives the iframe a real contentWindow; replace it with a stub so we
  // can observe the rpc-result postMessage. The source guard still matches
  // because dispatchPluginMessage uses this same object as the event source.
  function stubPostMessage(iframe: HTMLIFrameElement) {
    const post = vi.fn();
    Object.defineProperty(iframe, "contentWindow", { value: { postMessage: post }, configurable: true });
    return post;
  }

  it("fetches the plugin's own asset with the plugin token and returns a data URL", async () => {
    assetAwareFetch();
    const iframe = await mountIframe();
    const post = stubPostMessage(iframe);
    dispatchPluginMessage(iframe, { type: "rpc", id: 7, method: "assets.read", args: { path: "sun-live-aia171.jpg" } });

    await waitFor(() => {
      const call = post.mock.calls.find(([m]) => (m as { type?: string; id?: number }).type === "rpc-result" && (m as { id?: number }).id === 7);
      expect(call, "rpc-result for id 7 expected").toBeTruthy();
      const msg = call![0] as { ok: boolean; data: string };
      expect(msg.ok).toBe(true);
      expect(msg.data).toMatch(/^data:image\/jpeg;base64,/);
    });

    const assetCall = eveyFetchRawMock.mock.calls.find(([r]) => (r as { url: string }).url.includes("sun-live-aia171.jpg"));
    expect(assetCall, "asset endpoint should have been called").toBeTruthy();
    const req = assetCall![0] as { url: string; authToken: string };
    expect(req.url).toContain("/api/v1/plugins/plg-test1/assets/sun-live-aia171.jpg");
    expect(req.authToken).toBe("PLUGIN-TOKEN");
  });

  it("rejects a path-traversal asset request before any fetch", async () => {
    assetAwareFetch();
    const iframe = await mountIframe();
    const post = stubPostMessage(iframe);
    dispatchPluginMessage(iframe, { type: "rpc", id: 8, method: "assets.read", args: { path: "../../etc/passwd" } });

    await waitFor(() => {
      const call = post.mock.calls.find(([m]) => (m as { type?: string; id?: number }).type === "rpc-result" && (m as { id?: number }).id === 8);
      expect(call, "rpc-result for id 8 expected").toBeTruthy();
      expect((call![0] as { ok: boolean }).ok).toBe(false);
    });
    const traversalCall = eveyFetchRawMock.mock.calls.find(([r]) => (r as { url: string }).url.includes("etc/passwd"));
    expect(traversalCall).toBeFalsy();
  });
});

describe("PluginIframe media.request bridge", () => {
  async function ask(slot: string, onMediaRequest?: (items: unknown[]) => Promise<unknown>) {
    render(<PluginIframe pluginId="plg-test1" slot={slot} src="index.js" onMediaRequest={onMediaRequest} />);
    const iframe = (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
    const post = vi.fn();
    Object.defineProperty(iframe, "contentWindow", { value: { postMessage: post }, configurable: true });
    dispatchPluginMessage(iframe, { type: "rpc", id: 9, method: "media.request", args: { items: [{ type: "movie", tmdbId: 603 }] } });
    let result: { ok: boolean; error?: string; data?: unknown } | undefined;
    await waitFor(() => {
      const call = post.mock.calls.find(([m]) => (m as { type?: string; id?: number }).type === "rpc-result" && (m as { id?: number }).id === 9);
      expect(call, "rpc-result for id 9 expected").toBeTruthy();
      result = call![0] as typeof result;
    });
    return result!;
  }

  it("hands the films to the host's confirmation on an admin page that was given one", async () => {
    const onMediaRequest = vi.fn(async () => ({ requested: [] }));
    const res = await ask("admin.nav", onMediaRequest);
    expect(res).toMatchObject({ ok: true, data: { requested: [] } });
    expect(onMediaRequest).toHaveBeenCalledWith([{ type: "movie", tmdbId: 603 }]);
  });

  it("refuses it on an admin page of a plugin without the permission", async () => {
    const res = await ask("admin.nav");
    expect(res).toMatchObject({ ok: false, error: "method not permitted: media.request" });
  });

  it("refuses it outside an admin page, whatever the caller passed", async () => {
    const onMediaRequest = vi.fn(async () => ({}));
    const res = await ask("home.section", onMediaRequest);
    expect(res).toMatchObject({ ok: false, error: "method not permitted: media.request" });
    expect(onMediaRequest).not.toHaveBeenCalled();
  });
});

describe("PluginIframe keeps its hooks in order", () => {
  it("shows the load error when the bundle is refused, instead of crashing", async () => {
    eveyFetchRawMock.mockResolvedValue({ ok: false, status: 404, text: async () => "" });
    render(<PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" fillViewport />);
    expect(await screen.findByText("Front module failed to load")).toBeInTheDocument();
    expect(screen.queryByTitle(/plg-test1/)).toBeNull();
  });

  it("draws the frame when the token arrives after the first render, and nothing again on logout", async () => {
    mockToken = null;
    const { container, rerender } = render(<PluginIframe pluginId="plg-test1" slot="home.section" src="index.js" />);
    expect(container.innerHTML).toBe("");
    mockToken = "USER-ACCESS-TOKEN";
    rerender(<PluginIframe pluginId="plg-test1" slot="home.section" src="index.js" />);
    expect(await screen.findByTitle(/plg-test1/)).toBeInTheDocument();
    mockToken = null;
    rerender(<PluginIframe pluginId="plg-test1" slot="home.section" src="index.js" />);
    expect(container.innerHTML).toBe("");
  });
});

describe("PluginIframe fillViewport", () => {
  // The frame's place in the window, as the layout would report it.
  let top = 200;
  let observers: { cb: () => void; targets: Element[] }[] = [];
  let rect: { mockRestore: () => void };
  afterEach(() => {
    rect.mockRestore();
    vi.unstubAllGlobals();
  });
  beforeEach(() => {
    top = 200;
    observers = [];
    rect = vi.spyOn(HTMLIFrameElement.prototype, "getBoundingClientRect").mockImplementation(() => ({ top, bottom: 0, left: 0, right: 0, width: 0, height: 0, x: 0, y: top, toJSON: () => ({}) }) as DOMRect);
    vi.stubGlobal("ResizeObserver", class {
      entry: { cb: () => void; targets: Element[] };
      constructor(cb: () => void) { this.entry = { cb, targets: [] }; observers.push(this.entry); }
      observe(el: Element) { this.entry.targets.push(el); }
      unobserve() {}
      disconnect() { this.entry.targets = []; }
    });
    Object.defineProperty(window, "innerHeight", { value: 1000, configurable: true });
    Object.defineProperty(window, "scrollY", { value: 0, configurable: true });
  });

  async function mountFilling() {
    render(<div data-testid="page"><PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" fillViewport /></div>);
    return (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
  }

  it("fills the window from the frame's top down, whatever the plugin asks with resize", async () => {
    const iframe = await mountFilling();
    expect(iframe.style.height).toBe("784px");
    dispatchPluginMessage(iframe, { type: "resize", height: 300 });
    expect(iframe.style.height).toBe("784px");
  });

  it("does not grow when the window is resized while the page is scrolled", async () => {
    const iframe = await mountFilling();
    // Scrolled 150px down: the frame now sits 50px from the window's top.
    top = 50;
    Object.defineProperty(window, "scrollY", { value: 150, configurable: true });
    act(() => { window.dispatchEvent(new Event("resize")); });
    expect(iframe.style.height).toBe("784px");
    // The same through a scrolling ancestor rather than the window.
    Object.defineProperty(window, "scrollY", { value: 0, configurable: true });
    Object.defineProperty(screen.getByTestId("page"), "scrollTop", { value: 150, configurable: true });
    act(() => { window.dispatchEvent(new Event("resize")); });
    expect(iframe.style.height).toBe("784px");
  });

  it("measures again when what sits above the frame changes height", async () => {
    const iframe = await mountFilling();
    const watching = observers.filter((o) => o.targets.includes(screen.getByTestId("page")));
    expect(watching.length).toBeGreaterThan(0);
    // A section loaded above pushed the frame 100px down.
    top = 300;
    act(() => { for (const o of watching) o.cb(); });
    expect(iframe.style.height).toBe("684px");
  });

  it("leaves a frame that does not fill at the height its plugin asked for", async () => {
    render(<PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" />);
    const iframe = (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
    dispatchPluginMessage(iframe, { type: "resize", height: 300 });
    expect(iframe.style.height).toBe("300px");
  });
});

describe("PluginIframe media.mergeSeries bridge", () => {
  async function ask(slot: string, onMergeRequest?: (target: unknown) => Promise<unknown>, args: Record<string, unknown> = { from: "s-dup", into: "s-main" }, others: Record<string, unknown> = {}) {
    render(<PluginIframe pluginId="plg-test1" slot={slot} src="index.js" onMergeRequest={onMergeRequest} {...others} />);
    const iframe = (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
    const post = vi.fn();
    Object.defineProperty(iframe, "contentWindow", { value: { postMessage: post }, configurable: true });
    dispatchPluginMessage(iframe, { type: "rpc", id: 11, method: "media.mergeSeries", args });
    let result: { ok: boolean; error?: string; data?: unknown } | undefined;
    await waitFor(() => {
      const call = post.mock.calls.find(([m]) => (m as { type?: string; id?: number }).type === "rpc-result" && (m as { id?: number }).id === 11);
      expect(call, "rpc-result for id 11 expected").toBeTruthy();
      result = call![0] as typeof result;
    });
    return result!;
  }

  it("hands the two ids to the host's confirmation on an admin page that was given one", async () => {
    const onMergeRequest = vi.fn(async () => ({ moved: [], sourceRemoved: false }));
    const res = await ask("admin.nav", onMergeRequest, { from: "s-dup", into: "s-main", title: "Forged title" });
    expect(res).toMatchObject({ ok: true, data: { moved: [], sourceRemoved: false } });
    expect(onMergeRequest).toHaveBeenCalledWith({ from: "s-dup", into: "s-main" });
  });

  it("refuses it on an admin page of a plugin without media.merge, whatever else it holds", async () => {
    expect(await ask("admin.nav")).toMatchObject({ ok: false, error: "method not permitted: media.mergeSeries" });
    cleanup();
    const others = { onTrashRequest: vi.fn(async () => ({})), onPurgeRequest: vi.fn(async () => ({})), onMediaRequest: vi.fn(async () => ({})) };
    expect(await ask("admin.nav", undefined, undefined, others)).toMatchObject({ ok: false, error: "method not permitted: media.mergeSeries" });
    for (const fn of Object.values(others)) expect(fn).not.toHaveBeenCalled();
  });

  it("refuses it outside an admin page, whatever the caller passed", async () => {
    const onMergeRequest = vi.fn(async () => ({}));
    const res = await ask("home.section", onMergeRequest);
    expect(res).toMatchObject({ ok: false, error: "method not permitted: media.mergeSeries" });
    expect(onMergeRequest).not.toHaveBeenCalled();
  });

  it("refuses malformed ids before the host is asked", async () => {
    const onMergeRequest = vi.fn(async () => ({}));
    const res = await ask("admin.nav", onMergeRequest, { from: "s-dup", into: "s-dup" });
    expect(res).toMatchObject({ ok: false, error: "media.mergeSeries needs { from, into }: two different series ids" });
    expect(onMergeRequest).not.toHaveBeenCalled();
  });

  it("answers the plugin with the host's refusal", async () => {
    const res = await ask("admin.nav", async () => { throw new Error("cancelled"); });
    expect(res).toMatchObject({ ok: false, error: "cancelled" });
  });
});

describe("PluginIframe poster bridge", () => {
  const POSTER = "https://image.tmdb.org/t/p/w500/abc.jpg";
  const path = "/m/.evey-trash/a.mkv";
  const fetchSpy = vi.fn();
  beforeEach(() => {
    fetchSpy.mockReset();
    fetchSpy.mockResolvedValue(new Response(new Blob(["JPEG"]), { status: 200, headers: { "content-type": "image/jpeg" } }));
    vi.stubGlobal("fetch", fetchSpy);
    // The host turns the image into a thumbnail through a canvas the test DOM lacks.
    vi.stubGlobal("createImageBitmap", undefined);
  });
  afterEach(() => vi.unstubAllGlobals());

  async function call(iframe: HTMLIFrameElement, id: number, method: string, args: Record<string, unknown>) {
    const post = vi.fn();
    Object.defineProperty(iframe, "contentWindow", { value: { postMessage: post }, configurable: true });
    dispatchPluginMessage(iframe, { type: "rpc", id, method, args });
    let result: { ok: boolean; error?: string; data?: unknown } | undefined;
    await waitFor(() => {
      const hit = post.mock.calls.find(([m]) => (m as { type?: string; id?: number }).type === "rpc-result" && (m as { id?: number }).id === id);
      expect(hit, `rpc-result for id ${id} expected`).toBeTruthy();
      result = hit![0] as typeof result;
    });
    return result!;
  }
  const frame = async () => (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;

  it("refuses both poster calls outside an admin page, whatever the caller passed", async () => {
    const onTrashedPosterRequest = vi.fn(async () => new Blob());
    render(<PluginIframe pluginId="plg-test1" slot="home.section" src="index.js" onTrashRequest={vi.fn()} onTrashedPosterRequest={onTrashedPosterRequest} catalogPosters />);
    const iframe = await frame();
    expect(await call(iframe, 41, "media.trashedPoster", { path })).toMatchObject({ ok: false, error: "method not permitted: media.trashedPoster" });
    expect(await call(iframe, 42, "media.catalogPoster", { url: POSTER })).toMatchObject({ ok: false, error: "method not permitted: media.catalogPoster" });
    expect(onTrashedPosterRequest).not.toHaveBeenCalled();
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("refuses each on an admin page of a plugin without its permission", async () => {
    // media.trash alone: no catalog poster. media.gaps alone: no trashed poster.
    const first = render(<PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" onTrashRequest={vi.fn()} onTrashedPosterRequest={vi.fn(async () => new Blob())} />);
    expect(await call(await frame(), 43, "media.catalogPoster", { url: POSTER })).toMatchObject({ ok: false, error: "method not permitted: media.catalogPoster" });
    first.unmount();
    render(<PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" catalogPosters />);
    expect(await call(await frame(), 44, "media.trashedPoster", { path })).toMatchObject({ ok: false, error: "method not permitted: media.trashedPoster" });
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("asks the host for a trashed poster at the plugin poster width, and passes a missing one on", async () => {
    const onTrashedPosterRequest = vi.fn(async (_p: string, _w: number): Promise<Blob> => { throw new Error("no poster"); });
    render(<PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" onTrashRequest={vi.fn()} onTrashedPosterRequest={onTrashedPosterRequest} />);
    const iframe = await frame();
    expect(await call(iframe, 45, "media.trashedPoster", { path })).toMatchObject({ ok: false, error: "no poster" });
    expect(onTrashedPosterRequest).toHaveBeenCalledWith(path, 342);
    expect(await call(iframe, 46, "media.trashedPoster", { path: "" })).toMatchObject({ ok: false, error: "media.trashedPoster needs one trashed path" });
    expect(onTrashedPosterRequest).toHaveBeenCalledTimes(1);
  });

  it("fetches a catalog poster itself, at the URL it built, and nothing outside the allowlist", async () => {
    render(<PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" catalogPosters />);
    const iframe = await frame();
    await call(iframe, 47, "media.catalogPoster", { url: POSTER });
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    expect(fetchSpy).toHaveBeenCalledWith("https://image.tmdb.org/t/p/w342/abc.jpg", { method: "GET", mode: "cors", credentials: "omit", referrerPolicy: "no-referrer", redirect: "error" });
    for (const [id, url] of [[48, "https://evil.test/t/p/w342/abc.jpg"], [49, "https://image.tmdb.org@evil.test/t/p/w342/abc.jpg"], [50, "/api/v1/admin/users"]] as const) {
      expect(await call(iframe, id, "media.catalogPoster", { url })).toMatchObject({ ok: false, error: "media.catalogPoster needs a https://image.tmdb.org/t/p/<size>/<file> poster URL" });
    }
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    fetchSpy.mockResolvedValueOnce(new Response(null, { status: 404 }));
    expect(await call(iframe, 51, "media.catalogPoster", { url: POSTER })).toMatchObject({ ok: false, error: "no poster" });
  });
});

describe("PluginIframe trash bridge", () => {
  const handlers = () => ({
    onTrashRequest: vi.fn(async () => ({ trashed: [] })),
    onRestoreRequest: vi.fn(async () => ({ restored: [] })),
    onTrashedRequest: vi.fn(async () => ({ items: [], totalSize: 0 })),
    onPurgeRequest: vi.fn(async () => ({ purged: [] })),
  });

  async function call(iframe: HTMLIFrameElement, id: number, method: string, args: Record<string, unknown>) {
    const post = vi.fn();
    Object.defineProperty(iframe, "contentWindow", { value: { postMessage: post }, configurable: true });
    dispatchPluginMessage(iframe, { type: "rpc", id, method, args });
    let result: { ok: boolean; error?: string } | undefined;
    await waitFor(() => {
      const hit = post.mock.calls.find(([m]) => (m as { type?: string; id?: number }).type === "rpc-result" && (m as { id?: number }).id === id);
      expect(hit, `rpc-result for id ${id} expected`).toBeTruthy();
      result = hit![0] as typeof result;
    });
    return result!;
  }

  it("refuses trashed, purge and restore outside an admin page, whatever the caller passed", async () => {
    const h = handlers();
    render(<PluginIframe pluginId="plg-test1" slot="home.section" src="index.js" {...h} />);
    const iframe = (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
    expect(await call(iframe, 21, "media.trashed", {})).toMatchObject({ ok: false, error: "method not permitted: media.trashed" });
    expect(await call(iframe, 22, "media.purge", { all: true })).toMatchObject({ ok: false, error: "method not permitted: media.purge" });
    expect(await call(iframe, 23, "media.restore", { paths: ["/m/.evey-trash/a.mkv"] })).toMatchObject({ ok: false, error: "method not permitted: media.restore" });
    for (const fn of Object.values(h)) expect(fn).not.toHaveBeenCalled();
  });

  it("refuses them on an admin page of a plugin without the permission", async () => {
    render(<PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" />);
    const iframe = (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
    expect(await call(iframe, 24, "media.trashed", {})).toMatchObject({ ok: false, error: "method not permitted: media.trashed" });
    expect(await call(iframe, 25, "media.purge", { all: true })).toMatchObject({ ok: false, error: "method not permitted: media.purge" });
  });

  it("answers all four once the permission is known, even when it arrives after the first render", async () => {
    const h = handlers();
    // The plugin list is still loading: no handler yet.
    const { rerender } = render(<PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" />);
    const iframe = (await screen.findByTitle(/plg-test1/)) as HTMLIFrameElement;
    rerender(<PluginIframe pluginId="plg-test1" slot="admin.nav" src="index.js" {...h} />);
    expect(await call(iframe, 26, "media.trashed", {})).toMatchObject({ ok: true });
    expect(await call(iframe, 27, "media.purge", { all: true })).toMatchObject({ ok: true });
    expect(await call(iframe, 28, "media.restore", { paths: ["/m/.evey-trash/a.mkv"] })).toMatchObject({ ok: true });
    expect(await call(iframe, 29, "media.trash", { ids: ["m1"] })).toMatchObject({ ok: true });
    expect(h.onTrashedRequest).toHaveBeenCalledTimes(1);
    expect(h.onPurgeRequest).toHaveBeenCalledWith({ all: true });
  });
});
