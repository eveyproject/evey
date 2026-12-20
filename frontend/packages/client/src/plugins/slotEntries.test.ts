import { createElement, type ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import {
  PLUGIN_LIST_QUERY_KEY,
  PLUGIN_SETTLING_POLL_MS,
  pluginSettlingInterval,
  refreshPluginLists,
  useViewerListFollowsPluginStates,
} from "./slotEntries";

describe("refreshPluginLists", () => {
  it("reloads the viewer list a home is showing, not only the admin list", async () => {
    const client = new QueryClient();
    const viewer = vi.fn().mockResolvedValue({ plugins: [] });
    const admin = vi.fn().mockResolvedValue({ plugins: [] });
    // The home keeps its list fresh for a minute; the admin list is open beside it.
    const home = new QueryObserver(client, { queryKey: PLUGIN_LIST_QUERY_KEY, queryFn: viewer, staleTime: 60_000 });
    const panel = new QueryObserver(client, { queryKey: ["/api/v1/admin/plugins"], queryFn: admin, staleTime: 60_000 });
    const offHome = home.subscribe(() => {});
    const offPanel = panel.subscribe(() => {});
    await vi.waitFor(() => expect(viewer).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => expect(admin).toHaveBeenCalledTimes(1));

    await refreshPluginLists(client);

    expect(viewer).toHaveBeenCalledTimes(2);
    expect(admin).toHaveBeenCalledTimes(2);
    offHome();
    offPanel();
  });
});

describe("a plugin that is still starting", () => {
  afterEach(() => { vi.useRealTimers(); });

  it("is asked about again until it runs, then the admin list is left alone", async () => {
    vi.useFakeTimers();
    const client = new QueryClient();
    const states = ["PLUGIN_STATE_INITIALIZING", "PLUGIN_STATE_INITIALIZING", "PLUGIN_STATE_RUNNING"];
    const admin = vi.fn(async () => ({ plugins: [{ id: "weather", state: states[Math.min(admin.mock.calls.length - 1, 2)] }] }));
    const panel = new QueryObserver(client, {
      queryKey: ["/api/v1/admin/plugins"],
      queryFn: admin,
      refetchInterval: (query) => pluginSettlingInterval(query.state.data?.plugins),
    });
    const off = panel.subscribe(() => {});
    await vi.advanceTimersByTimeAsync(0);
    expect(admin).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(PLUGIN_SETTLING_POLL_MS);
    await vi.advanceTimersByTimeAsync(PLUGIN_SETTLING_POLL_MS);
    expect(admin).toHaveBeenCalledTimes(3);
    expect(panel.getCurrentResult().data?.plugins[0].state).toBe("PLUGIN_STATE_RUNNING");

    await vi.advanceTimersByTimeAsync(PLUGIN_SETTLING_POLL_MS * 5);
    expect(admin).toHaveBeenCalledTimes(3);
    off();
  });

  it("asks nothing again when every plugin is at rest", () => {
    expect(pluginSettlingInterval(undefined)).toBe(false);
    expect(pluginSettlingInterval([{ id: "a", state: "PLUGIN_STATE_RUNNING" }, { id: "b", state: "PLUGIN_STATE_STOPPED" }])).toBe(false);
    expect(pluginSettlingInterval([{ id: "a", state: "PLUGIN_STATE_INITIALIZING" }])).toBe(PLUGIN_SETTLING_POLL_MS);
  });

  it("reloads the viewer list once it has changed state, so its slots appear in the open tab", async () => {
    const client = new QueryClient();
    const viewer = vi.fn().mockResolvedValue({ plugins: [] });
    const home = new QueryObserver(client, { queryKey: PLUGIN_LIST_QUERY_KEY, queryFn: viewer, staleTime: 60_000 });
    const offHome = home.subscribe(() => {});
    await vi.waitFor(() => expect(home.getCurrentResult().isSuccess).toBe(true));
    const wrapper = ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client }, children);
    type List = Array<{ id: string; state: string }> | undefined;
    const starting: List = [{ id: "weather", state: "PLUGIN_STATE_INITIALIZING" }];

    const hook = renderHook(({ plugins }: { plugins: List }) => useViewerListFollowsPluginStates(plugins), {
      wrapper,
      initialProps: { plugins: undefined as List },
    });
    hook.rerender({ plugins: starting });
    // The same states fetched again are not a change.
    hook.rerender({ plugins: [{ id: "weather", state: "PLUGIN_STATE_INITIALIZING" }] });
    expect(viewer).toHaveBeenCalledTimes(1);

    hook.rerender({ plugins: [{ id: "weather", state: "PLUGIN_STATE_RUNNING" }] });
    await vi.waitFor(() => expect(viewer).toHaveBeenCalledTimes(2));
    offHome();
  });
});

describe("server-driven UI surfaces of a slot", () => {
  const plugins = [
    { id: "frame", name: "Weather", webRoot: "dist", frontend: [{ slot: "home.section", src: "dist/a.js" }] },
    { id: "native", name: "Stats", version: "1.2.0", sdui: [{ slot: "home.section" }, { slot: "media.detail.sidebar" }] },
    { id: "both", frontend: [{ slot: "admin.nav", src: "a.js" }], sdui: [{ slot: "home.section" }] },
    { id: "off", enabled: false, sdui: [{ slot: "home.section" }] },
    { name: "no id", sdui: [{ slot: "home.section" }] },
  ];

  it("lists the plugins that fill the slot natively, apart from its frames", async () => {
    const { resolveSduiEntries, resolveSlotEntries } = await import("./slotEntries");
    expect(resolveSduiEntries(plugins, "home.section")).toEqual([
      { pluginId: "native", name: "Stats", version: "1.2.0" },
      { pluginId: "both", name: "both", version: undefined },
    ]);
    expect(resolveSduiEntries(plugins, "media.detail.sidebar").map((e) => e.pluginId)).toEqual(["native"]);
    expect(resolveSduiEntries(plugins, "player.overlay")).toEqual([]);
    expect(resolveSduiEntries(undefined, "home.section")).toEqual([]);
    // A frame host never receives a surface it would load as a frame with no source.
    expect(resolveSlotEntries(plugins, "home.section").map((e) => e.pluginId)).toEqual(["frame"]);
  });

  it("honours the home's placement filters", async () => {
    const { resolveSduiEntries } = await import("./slotEntries");
    expect(resolveSduiEntries(plugins, "home.section", { pluginId: "both" }).map((e) => e.pluginId)).toEqual(["both"]);
    expect(resolveSduiEntries(plugins, "home.section", { excludeRegistered: new Set(["native"]) }).map((e) => e.pluginId)).toEqual(["both"]);
  });

  it("counts a plugin as filling a slot whether by a frame or natively", async () => {
    const { pluginFillsSlot } = await import("./slotEntries");
    expect(pluginFillsSlot(plugins[0], "home.section")).toBe(true);
    expect(pluginFillsSlot(plugins[1], "home.section")).toBe(true);
    expect(pluginFillsSlot(plugins[2], "admin.nav")).toBe(true);
    expect(pluginFillsSlot(plugins[1], "admin.nav")).toBe(false);
    expect(pluginFillsSlot({}, "home.section")).toBe(false);
  });
});

describe("a slot declared both as a web module and as a native surface", () => {
  // What the server lists: the kind the plugin's UI mode chooses in
  // `frontend` or `sdui`, the other one under `held`.
  const nativeMode = { id: "dual", name: "Dual", webRoot: "dist", frontend: [], sdui: [{ slot: "home.section" }], held: { frontend: [{ slot: "home.section", src: "dist/home.js" }], sdui: [] } };
  const webviewMode = { id: "dual", name: "Dual", webRoot: "dist", frontend: [{ slot: "home.section", src: "dist/home.js" }], sdui: [], held: { frontend: [], sdui: [{ slot: "home.section" }] } };

  it("is drawn once: natively in native mode, as a frame in webview mode", async () => {
    const { resolveSduiEntries, resolveSlotEntries } = await import("./slotEntries");
    expect(resolveSlotEntries([nativeMode], "home.section")).toEqual([]);
    expect(resolveSduiEntries([nativeMode], "home.section").map((e) => e.pluginId)).toEqual(["dual"]);
    expect(resolveSlotEntries([webviewMode], "home.section").map((e) => e.entryPath)).toEqual(["home.js"]);
    expect(resolveSduiEntries([webviewMode], "home.section")).toEqual([]);
  });

  it("keeps its web module on a host that draws frames only, whatever the mode", async () => {
    const { resolveSlotEntries } = await import("./slotEntries");
    expect(resolveSlotEntries([nativeMode], "home.section", { withHeld: true }).map((e) => e.entryPath)).toEqual(["home.js"]);
    // Not twice when the frame is already the chosen kind.
    expect(resolveSlotEntries([webviewMode], "home.section", { withHeld: true }).map((e) => e.entryPath)).toEqual(["home.js"]);
    // A held module of another slot is not pulled in.
    expect(resolveSlotEntries([nativeMode], "home.hero", { withHeld: true })).toEqual([]);
  });

  it("counts as filling the slot in both modes", async () => {
    const { pluginFillsSlot } = await import("./slotEntries");
    expect(pluginFillsSlot(nativeMode, "home.section")).toBe(true);
    expect(pluginFillsSlot(webviewMode, "home.section")).toBe(true);
  });
});
