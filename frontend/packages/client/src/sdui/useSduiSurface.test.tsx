import { createElement, useEffect, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("@evey/api", () => ({ eveyFetch: vi.fn(), getAdminPluginServiceListPluginsQueryKey: () => ["/api/v1/admin/plugins"] }));
vi.mock("@evey/store", () => ({ useAuthStore: vi.fn() }));

import { eveyFetch } from "@evey/api";
import { useAuthStore } from "@evey/store";
import { PLUGIN_LIST_QUERY_KEY } from "../plugins/slotEntries";
import { SDUI_REQUEST_TIMEOUT_MS, sduiQueryKey, sduiRetryDelay, sduiViewer, useSduiSurface, type SduiSurfaceOptions } from "./useSduiSurface";

const fetchMock = eveyFetch as ReturnType<typeof vi.fn>;
const authMock = useAuthStore as unknown as ReturnType<typeof vi.fn>;

function signedIn(on: boolean) {
  authMock.mockImplementation((selector: (s: { accessToken: string | null }) => unknown) => selector({ accessToken: on ? "token" : null }));
}

/** A session token of the given account and profile. */
function tokenOf(sub: string, profile: string): string {
  return `h.${btoa(JSON.stringify({ sub, profile_id: profile }))}.s`;
}

function signedInAs(sub: string, profile: string) {
  authMock.mockImplementation((selector: (s: { accessToken: string | null }) => unknown) => selector({ accessToken: tokenOf(sub, profile) }));
}

/** A request that answers when the test says so. */
function pending<T = unknown>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

/** Under fake timers: lets the time pass, then what it started reach the hook (one more millisecond). */
async function after(ms: number) {
  await act(() => vi.advanceTimersByTimeAsync(ms));
  await act(() => vi.advanceTimersByTimeAsync(1));
}

/**
 * Under real timers: answers the request, then leaves the answer the time
 * to reach the cache and the hook. A check made in the same tick would pass
 * before a late answer had done its damage.
 */
async function answer(request: { resolve: (v: unknown) => void }, value: unknown) {
  await act(async () => {
    request.resolve(value);
    await new Promise((r) => setTimeout(r, 40));
  });
}

const text = (value: string) => [{ type: "text", value, tone: "default", size: "md", weight: "regular" }];
const rate = { type: "invoke", name: "rate", params: {} } as const;

function mount(overrides: Partial<SduiSurfaceOptions> = {}, client = new QueryClient()) {
  const onNavigate = vi.fn();
  const wrapper = ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client }, children);
  const hook = renderHook(
    () => useSduiSurface({ pluginId: "plg-notes", slot: "media.detail.sidebar", context: { mediaId: "m1" }, surface: "tv", onNavigate, ...overrides }),
    { wrapper },
  );
  return { ...hook, client, onNavigate };
}

const doc = (value: string) => ({ version: 1, nodes: [{ type: "text", value }] });

beforeEach(() => {
  vi.clearAllMocks();
  signedIn(true);
});

describe("useSduiSurface", () => {
  it("asks the server for the slot's document, with the slot's context and the schema version it renders", async () => {
    fetchMock.mockResolvedValue(doc("Seen twice"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    expect(fetchMock).toHaveBeenCalledWith({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar",
      method: "GET",
      params: { surface: "tv", version: 1, mediaId: "m1" },
      signal: expect.any(AbortSignal),
    });
    expect(result.current.doc?.nodes).toEqual([{ type: "text", value: "Seen twice", tone: "default", size: "md", weight: "regular" }]);
    expect(result.current.isError).toBe(false);
  });

  it("sends only the context the slot has", async () => {
    fetchMock.mockResolvedValue(doc("x"));
    const { result } = mount({ slot: "home.section", context: undefined, surface: "web" });
    await waitFor(() => expect(result.current.doc).toBeDefined());
    expect(fetchMock.mock.calls[0][0].params).toEqual({ surface: "web", version: 1 });

    fetchMock.mockClear();
    const library = mount({ slot: "library.sidebar", context: { libraryId: "lib1", mediaId: 7 }, surface: "mobile" });
    await waitFor(() => expect(library.result.current.doc).toBeDefined());
    expect(fetchMock.mock.calls[0][0].params).toEqual({ surface: "mobile", version: 1, libraryId: "lib1" });
  });

  it("sanitizes what the server sends: this client may be older than its server", async () => {
    fetchMock.mockResolvedValue({
      version: 1,
      nodes: [
        { type: "hologram", fallback: { type: "text", value: "fallback" } },
        { type: "link", label: "out", to: "https://example.org" },
      ],
    });
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());
    expect(result.current.doc?.nodes).toEqual([
      { type: "text", value: "fallback", tone: "default", size: "md", weight: "regular" },
      { type: "link", label: "out", to: "", tone: "default" },
    ]);
  });

  it("renders nothing of a document of another schema version", async () => {
    fetchMock.mockResolvedValue({ version: 2, nodes: [{ type: "text", value: "from the future" }] });
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());
    expect(result.current.doc?.nodes).toEqual([]);
  });

  it("does not ask before the viewer is signed in", async () => {
    signedIn(false);
    const { result } = mount();
    await new Promise((r) => setTimeout(r, 20));
    expect(fetchMock).not.toHaveBeenCalled();
    expect(result.current.doc).toBeUndefined();
  });

  it("reports a plugin that does not answer", async () => {
    fetchMock.mockRejectedValue(new Error("504"));
    const { result } = mount();
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.doc).toBeUndefined();
  });

  it("hands an invoke action to the plugin and shows the document it answers", async () => {
    fetchMock.mockResolvedValueOnce(doc("0 stars"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    fetchMock.mockResolvedValueOnce(doc("4 stars"));
    act(() => result.current.runAction({ type: "invoke", name: "rate", params: { stars: "4" } }));
    await waitFor(() => expect(result.current.doc?.nodes).toEqual([{ type: "text", value: "4 stars", tone: "default", size: "md", weight: "regular" }]));

    expect(fetchMock).toHaveBeenLastCalledWith({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar/actions",
      method: "POST",
      params: { surface: "tv", version: 1, mediaId: "m1" },
      data: { name: "rate", params: { stars: "4" } },
      signal: expect.any(AbortSignal),
    });
    expect(result.current.busy).toBe(false);
  });

  it("sends what the viewer typed with the action, as parameters of their own", async () => {
    fetchMock.mockResolvedValueOnce(doc("search"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    fetchMock.mockResolvedValueOnce(doc("results"));
    act(() => result.current.runAction({ type: "invoke", name: "search", params: { scope: "city" } }, { q: "Springfield" }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    expect(fetchMock.mock.calls[1][0].data).toEqual({ name: "search", params: { scope: "city", q: "Springfield" } });
  });

  it("never lets what was typed replace a parameter of the document, grow the map past its limit, or run long", async () => {
    fetchMock.mockResolvedValueOnce(doc("search"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    const full = Object.fromEntries(Array.from({ length: 16 }, (_, i) => [`p${i}`, "set"]));
    fetchMock.mockResolvedValueOnce(doc("one"));
    act(() => result.current.runAction({ type: "invoke", name: "save", params: full }, { p0: "typed", extra: "typed" }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    expect(fetchMock.mock.calls[1][0].data.params).toEqual(full);
    await waitFor(() => expect(result.current.busy).toBe(false));

    fetchMock.mockResolvedValueOnce(doc("two"));
    act(() => result.current.runAction({ type: "invoke", name: "search", params: {} }, { q: "é".repeat(900) }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));
    expect(Array.from(fetchMock.mock.calls[2][0].data.params.q as string)).toHaveLength(500);
  });

  it("gives what was typed to an invoke action only", async () => {
    fetchMock.mockResolvedValue(doc("search"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());
    act(() => result.current.runAction({ type: "refresh" }, { q: "typed" }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    expect(fetchMock.mock.calls[1][0].method ?? "GET").toBe("GET");
    expect(JSON.stringify(fetchMock.mock.calls[1][0])).not.toContain("typed");
  });

  it("keeps the document on screen when an action fails", async () => {
    fetchMock.mockResolvedValueOnce(doc("0 stars"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    fetchMock.mockRejectedValueOnce(new Error("504"));
    act(() => result.current.runAction({ type: "invoke", name: "rate", params: {} }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(result.current.busy).toBe(false));
    expect(result.current.doc?.nodes).toEqual([{ type: "text", value: "0 stars", tone: "default", size: "md", weight: "regular" }]);
    expect(result.current.isError).toBe(false);
  });

  it("asks again on a refresh action", async () => {
    fetchMock.mockResolvedValueOnce(doc("old"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    fetchMock.mockResolvedValueOnce(doc("new"));
    act(() => result.current.runAction({ type: "refresh" }));
    await waitFor(() => expect(result.current.doc?.nodes).toEqual([{ type: "text", value: "new", tone: "default", size: "md", weight: "regular" }]));
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock.mock.calls[1][0].method).toBe("GET");
  });

  it("gives a navigate action and a link to the app's router, and ignores what goes nowhere", async () => {
    fetchMock.mockResolvedValue(doc("x"));
    const { result, onNavigate } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    act(() => result.current.runAction({ type: "navigate", to: "/media/m2" }));
    act(() => result.current.navigate("/library/lib1"));
    act(() => result.current.navigate(""));
    act(() => result.current.runAction(null));

    expect(onNavigate.mock.calls).toEqual([["/media/m2"], ["/library/lib1"]]);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("reloads with the plugin list: its query sits under the list's key", () => {
    expect(sduiQueryKey("plg-notes", "home.section").slice(0, PLUGIN_LIST_QUERY_KEY.length)).toEqual([...PLUGIN_LIST_QUERY_KEY]);
    expect(sduiQueryKey("plg-notes", "home.section", "m1")).not.toEqual(sduiQueryKey("plg-notes", "home.section", "m2"));
  });

  it("asks again on its own at the document's refresh interval", async () => {
    vi.useFakeTimers();
    try {
      fetchMock.mockResolvedValue({ version: 1, refresh: 10, nodes: [{ type: "text", value: "tick" }] });
      mount();
      await act(() => vi.advanceTimersByTimeAsync(0));
      expect(fetchMock).toHaveBeenCalledTimes(1);
      await act(() => vi.advanceTimersByTimeAsync(10_000));
      expect(fetchMock).toHaveBeenCalledTimes(2);
      await act(() => vi.advanceTimersByTimeAsync(10_000));
      expect(fetchMock).toHaveBeenCalledTimes(3);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("useSduiSurface: a refresh and an action at the same time", () => {
  it("does not let a refresh asked before the action put the old document back", async () => {
    fetchMock.mockResolvedValueOnce(doc("old"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    const late = pending();
    fetchMock.mockReturnValueOnce(late.promise);
    act(() => result.current.runAction({ type: "refresh" }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));

    fetchMock.mockResolvedValueOnce(doc("new"));
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(result.current.doc?.nodes).toEqual(text("new")));

    await answer(late, doc("old"));
    expect(result.current.doc?.nodes).toEqual(text("new"));
  });

  it("does not let a refresh started while the action runs win over the action's answer", async () => {
    fetchMock.mockResolvedValueOnce(doc("old"));
    const { result, client } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    const action = pending();
    fetchMock.mockReturnValueOnce(action.promise);
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));

    // Something else reloads the surface meanwhile (the plugin list, a timer).
    const during = pending();
    fetchMock.mockReturnValueOnce(during.promise);
    act(() => void client.invalidateQueries({ queryKey: PLUGIN_LIST_QUERY_KEY }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));

    await answer(action, doc("new"));
    expect(result.current.doc?.nodes).toEqual(text("new"));
    await answer(during, doc("old"));
    expect(result.current.doc?.nodes).toEqual(text("new"));
    expect(result.current.busy).toBe(false);
  });

  it("sends one action for two presses in the same tick", async () => {
    fetchMock.mockResolvedValueOnce(doc("0"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    const action = pending();
    fetchMock.mockReturnValue(action.promise);
    act(() => {
      result.current.runAction(rate);
      result.current.runAction(rate);
    });
    await waitFor(() => expect(result.current.busy).toBe(true));
    act(() => result.current.runAction(rate));
    expect(fetchMock.mock.calls.filter((c) => c[0].method === "POST")).toHaveLength(1);

    await answer(action, doc("1"));
    await waitFor(() => expect(result.current.busy).toBe(false));
    // Once it is answered, the next press is a new action.
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(fetchMock.mock.calls.filter((c) => c[0].method === "POST")).toHaveLength(2));
  });
});

describe("useSduiSurface: one document per viewer", () => {
  it("names the account and the profile of a session", () => {
    expect(sduiViewer(tokenOf("usr-1", "prf-a"))).toBe("usr-1/prf-a");
    expect(sduiViewer(tokenOf("usr-1", "prf-a"))).not.toBe(sduiViewer(tokenOf("usr-1", "prf-b")));
    expect(sduiViewer(null)).toBe("");
    // A token it cannot read still tells two sessions apart.
    expect(sduiViewer("opaque-one")).not.toBe(sduiViewer("opaque-two"));
    expect(sduiQueryKey("p", "s", "m", "l", "usr-1/prf-a")).not.toEqual(sduiQueryKey("p", "s", "m", "l", "usr-1/prf-b"));
  });

  it("never shows a profile the document of the one before it", async () => {
    signedInAs("usr-1", "prf-a");
    fetchMock.mockResolvedValueOnce(doc("city of A"));
    const { result, rerender } = mount();
    await waitFor(() => expect(result.current.doc?.nodes).toEqual(text("city of A")));

    const forB = pending();
    fetchMock.mockReturnValueOnce(forB.promise);
    signedInAs("usr-1", "prf-b");
    rerender();
    expect(result.current.doc).toBeUndefined();
    await act(async () => {
      forB.resolve(doc("city of B"));
      await Promise.resolve();
    });
    await waitFor(() => expect(result.current.doc?.nodes).toEqual(text("city of B")));
  });

  it("drops the answer to an action whose sender has left", async () => {
    signedInAs("usr-1", "prf-a");
    fetchMock.mockResolvedValueOnce(doc("A"));
    const { result, rerender, client } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    const action = pending();
    fetchMock.mockReturnValueOnce(action.promise);
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));

    fetchMock.mockResolvedValueOnce(doc("B"));
    signedInAs("usr-1", "prf-b");
    rerender();
    await waitFor(() => expect(result.current.doc?.nodes).toEqual(text("B")));

    await answer(action, doc("written by A"));
    expect(result.current.doc?.nodes).toEqual(text("B"));
    expect(result.current.notice).toBeNull();
    const kept = client.getQueryCache().getAll().map((q) => JSON.stringify(q.state.data ?? null));
    expect(kept.some((d) => d.includes("written by A"))).toBe(false);
    // The new viewer's own presses are not held by the one that left.
    fetchMock.mockResolvedValueOnce(doc("B rated"));
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(result.current.doc?.nodes).toEqual(text("B rated")));
  });

  it("says nothing to the next viewer about an action that failed for the one before", async () => {
    signedInAs("usr-1", "prf-a");
    fetchMock.mockResolvedValueOnce(doc("A"));
    const { result, rerender } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());
    fetchMock.mockRejectedValueOnce(new Error("504"));
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(result.current.notice).toBe("action"));

    fetchMock.mockResolvedValueOnce(doc("B"));
    signedInAs("usr-1", "prf-b");
    rerender();
    await waitFor(() => expect(result.current.doc?.nodes).toEqual(text("B")));
    expect(result.current.notice).toBeNull();
  });
});

describe("useSduiSurface: an action answered after its surface is gone", () => {
  it("writes nothing into a cache that was emptied after the surface left", async () => {
    fetchMock.mockResolvedValueOnce(doc("shown"));
    const { result, unmount, client } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    const action = pending();
    fetchMock.mockReturnValueOnce(action.promise);
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));

    // The screen is left and the session's cache emptied, as a sign-out does.
    unmount();
    client.clear();
    await answer(action, doc("answered late"));
    expect(client.getQueryCache().getAll().filter((q) => q.state.data !== undefined)).toEqual([]);
  });

  it("leaves the same surface, opened again, its own document and its own request", async () => {
    fetchMock.mockResolvedValueOnce(doc("first visit"));
    const first = mount();
    await waitFor(() => expect(first.result.current.doc).toBeDefined());

    const action = pending();
    fetchMock.mockReturnValueOnce(action.promise);
    act(() => first.result.current.runAction(rate));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    first.unmount();
    first.client.clear();

    // The same surface again, on the same cache: its first request is on its way.
    const opening = pending();
    fetchMock.mockReturnValueOnce(opening.promise);
    const second = mount({}, first.client);
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));

    // The first visit's action is answered now: it neither shows its document
    // here nor takes this surface's own request away.
    await answer(action, doc("answered late"));
    expect(second.result.current.doc).toBeUndefined();
    await answer(opening, doc("second visit"));
    expect(second.result.current.doc?.nodes).toEqual(text("second visit"));
    expect(second.result.current.notice).toBeNull();
    expect(second.result.current.busy).toBe(false);
  });

  it("does not land over the newer document of the surface opened again", async () => {
    fetchMock.mockResolvedValueOnce(doc("first visit"));
    const first = mount();
    await waitFor(() => expect(first.result.current.doc).toBeDefined());

    const action = pending();
    fetchMock.mockReturnValueOnce(action.promise);
    act(() => first.result.current.runAction(rate));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    first.unmount();
    first.client.clear();

    fetchMock.mockResolvedValueOnce(doc("second visit"));
    const second = mount({}, first.client);
    await waitFor(() => expect(second.result.current.doc?.nodes).toEqual(text("second visit")));

    await answer(action, doc("answered late"));
    expect(second.result.current.doc?.nodes).toEqual(text("second visit"));
    expect(second.result.current.notice).toBeNull();
    // The surface on screen still sends its own actions.
    fetchMock.mockResolvedValueOnce(doc("rated"));
    act(() => second.result.current.runAction(rate));
    await waitFor(() => expect(second.result.current.doc?.nodes).toEqual(text("rated")));
  });

  it("still takes its action's answer when React sets it up, cleans it up and sets it up again", async () => {
    const client = new QueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client }, children);
    const steps: string[] = [];
    fetchMock.mockResolvedValue(doc("shown"));
    const { result } = renderHook(
      () => {
        useEffect(() => {
          steps.push("setup");
          return () => {
            steps.push("cleanup");
          };
        }, []);
        return useSduiSurface({ pluginId: "plg-notes", slot: "media.detail.sidebar", context: { mediaId: "m1" }, surface: "tv", onNavigate: () => {} });
      },
      { wrapper, reactStrictMode: true },
    );
    await waitFor(() => expect(result.current.doc).toBeDefined());
    // Without this sequence the test would prove nothing about a second setup.
    expect(steps).toEqual(["setup", "cleanup", "setup"]);

    fetchMock.mockImplementation((req: { method: string }) => Promise.resolve(doc(req.method === "POST" ? "rated" : "shown")));
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(result.current.doc?.nodes).toEqual(text("rated")));
    expect(result.current.notice).toBeNull();
  });

  it("says nothing when the action of a surface that left fails", async () => {
    fetchMock.mockResolvedValueOnce(doc("first visit"));
    const first = mount();
    await waitFor(() => expect(first.result.current.doc).toBeDefined());
    const action = pending();
    fetchMock.mockReturnValueOnce(action.promise);
    act(() => first.result.current.runAction(rate));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    first.unmount();

    const second = mount({}, first.client);
    await waitFor(() => expect(second.result.current.doc).toBeDefined());
    await act(async () => {
      action.reject(new Error("504"));
      await new Promise((r) => setTimeout(r, 40));
    });
    expect(second.result.current.notice).toBeNull();
    expect(second.result.current.doc?.nodes).toEqual(text("first visit"));
  });
});

describe("useSduiSurface: failures", () => {
  it("keeps the last document and says so when a refresh fails, then says nothing once it is back", async () => {
    vi.useFakeTimers();
    try {
      fetchMock.mockResolvedValueOnce({ version: 1, refresh: 10, nodes: [{ type: "text", value: "fresh" }] });
      const { result } = mount();
      await after(0);
      expect(result.current.notice).toBeNull();

      fetchMock.mockRejectedValueOnce(Object.assign(new Error("504"), { httpStatus: 504 }));
      await after(10_000);
      expect(result.current.doc?.nodes).toEqual(text("fresh"));
      expect(result.current.isError).toBe(false);
      expect(result.current.notice).toBe("stale");

      fetchMock.mockResolvedValueOnce({ version: 1, refresh: 10, nodes: [{ type: "text", value: "back" }] });
      await after(sduiRetryDelay(1));
      expect(result.current.doc?.nodes).toEqual(text("back"));
      expect(result.current.notice).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("tells the viewer an action did not go through, until the next one does", async () => {
    fetchMock.mockResolvedValueOnce(doc("0 stars"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    fetchMock.mockRejectedValueOnce(new Error("504"));
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(result.current.notice).toBe("action"));
    expect(result.current.doc?.nodes).toEqual(text("0 stars"));
    expect(result.current.busy).toBe(false);

    fetchMock.mockResolvedValueOnce(doc("1 star"));
    act(() => result.current.runAction(rate));
    await waitFor(() => expect(result.current.doc?.nodes).toEqual(text("1 star")));
    expect(result.current.notice).toBeNull();
  });

  it("asks again soon after a first failure, then less and less often", async () => {
    vi.useFakeTimers();
    try {
      fetchMock.mockRejectedValue(Object.assign(new Error("504"), { httpStatus: 504 }));
      const { result } = mount();
      await after(0);
      expect(result.current.isError).toBe(true);
      expect(fetchMock).toHaveBeenCalledTimes(1);
      expect([1, 2, 3, 4, 9].map(sduiRetryDelay)).toEqual([2_000, 5_000, 15_000, 30_000, 30_000]);
      for (const [wait, calls] of [[2_000, 2], [5_000, 3], [15_000, 4], [30_000, 5], [30_000, 6]] as const) {
        await after(wait - 200);
        expect(fetchMock).toHaveBeenCalledTimes(calls - 1);
        await after(200);
        expect(fetchMock).toHaveBeenCalledTimes(calls);
      }
      // The plugin is back (it was being woken): the surface shows.
      fetchMock.mockResolvedValue(doc("awake"));
      await after(30_000);
      expect(result.current.doc?.nodes).toEqual(text("awake"));
      expect(result.current.isError).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it.each([404, 400, 403])("does not ask again on a timer after a %i: the surface is not there for this viewer", async (status) => {
    vi.useFakeTimers();
    try {
      fetchMock.mockRejectedValue(Object.assign(new Error("no"), { httpStatus: status }));
      const { result } = mount();
      await after(0);
      expect(result.current.isGone).toBe(true);
      expect(result.current.isError).toBe(false);
      expect(result.current.notice).toBeNull();
      await after(10 * 60_000);
      expect(fetchMock).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("takes a surface away when the server says it is gone, and brings it back when the plugin list reloads", async () => {
    vi.useFakeTimers();
    try {
      fetchMock.mockResolvedValueOnce({ version: 1, refresh: 10, nodes: [{ type: "text", value: "shown" }] });
      const { result, client } = mount();
      await after(0);
      expect(result.current.doc).toBeDefined();

      fetchMock.mockRejectedValueOnce(Object.assign(new Error("gone"), { httpStatus: 404 }));
      await after(10_000);
      expect(result.current.doc).toBeUndefined();
      expect(result.current.isGone).toBe(true);
      expect(result.current.notice).toBeNull();

      fetchMock.mockResolvedValueOnce(doc("installed again"));
      await act(async () => {
        await client.invalidateQueries({ queryKey: PLUGIN_LIST_QUERY_KEY });
      });
      await after(0);
      expect(result.current.doc?.nodes).toEqual(text("installed again"));
      expect(result.current.isGone).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it.each([408, 429, 502, 504])("keeps asking after a %i", async (status) => {
    vi.useFakeTimers();
    try {
      fetchMock.mockRejectedValue(Object.assign(new Error("later"), { httpStatus: status }));
      const { result } = mount();
      await after(0);
      expect(result.current.isGone).toBe(false);
      expect(result.current.isError).toBe(true);
      await after(2_000);
      expect(fetchMock).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });

  // A request that only ends when it is given up, as a server that went away.
  function hangs() {
    fetchMock.mockImplementation(
      ({ signal }: { signal?: AbortSignal }) =>
        new Promise((_resolve, reject) => signal?.addEventListener("abort", () => reject(new Error("aborted")))),
    );
  }

  it("gives up a document that does not come, without waiting for the general timeout", async () => {
    vi.useFakeTimers();
    try {
      hangs();
      const { result } = mount();
      await after(SDUI_REQUEST_TIMEOUT_MS - 200);
      expect(result.current.isError).toBe(false);
      await after(200);
      expect(result.current.isError).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it("gives the controls back when an action is never answered", async () => {
    vi.useFakeTimers();
    try {
      fetchMock.mockResolvedValueOnce(doc("0 stars"));
      const { result } = mount();
      await after(0);
      hangs();
      act(() => result.current.runAction(rate));
      await after(SDUI_REQUEST_TIMEOUT_MS - 200);
      expect(result.current.busy).toBe(true);
      await after(200);
      expect(result.current.busy).toBe(false);
      expect(result.current.notice).toBe("action");
      expect(result.current.doc?.nodes).toEqual(text("0 stars"));
    } finally {
      vi.useRealTimers();
    }
  });
});

