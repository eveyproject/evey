import { createElement, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("@evey/api", () => ({ eveyFetch: vi.fn(), getAdminPluginServiceListPluginsQueryKey: () => ["/api/v1/admin/plugins"] }));
vi.mock("@evey/store", () => ({ useAuthStore: vi.fn() }));

import { eveyFetch } from "@evey/api";
import { useAuthStore } from "@evey/store";
import { PLUGIN_LIST_QUERY_KEY } from "../plugins/slotEntries";
import { sduiQueryKey, useSduiSurface, type SduiSurfaceOptions } from "./useSduiSurface";

const fetchMock = eveyFetch as ReturnType<typeof vi.fn>;
const authMock = useAuthStore as unknown as ReturnType<typeof vi.fn>;

function signedIn(on: boolean) {
  authMock.mockImplementation((selector: (s: { accessToken: string | null }) => unknown) => selector({ accessToken: on ? "token" : null }));
}

function mount(overrides: Partial<SduiSurfaceOptions> = {}) {
  const client = new QueryClient();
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
    });
    expect(result.current.doc?.nodes).toEqual([{ type: "text", value: "Seen twice", tone: "default", size: "md" }]);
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
      { type: "text", value: "fallback", tone: "default", size: "md" },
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
    await waitFor(() => expect(result.current.doc?.nodes).toEqual([{ type: "text", value: "4 stars", tone: "default", size: "md" }]));

    expect(fetchMock).toHaveBeenLastCalledWith({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar/actions",
      method: "POST",
      params: { surface: "tv", version: 1, mediaId: "m1" },
      data: { name: "rate", params: { stars: "4" } },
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
    expect(result.current.doc?.nodes).toEqual([{ type: "text", value: "0 stars", tone: "default", size: "md" }]);
    expect(result.current.isError).toBe(false);
  });

  it("asks again on a refresh action", async () => {
    fetchMock.mockResolvedValueOnce(doc("old"));
    const { result } = mount();
    await waitFor(() => expect(result.current.doc).toBeDefined());

    fetchMock.mockResolvedValueOnce(doc("new"));
    act(() => result.current.runAction({ type: "refresh" }));
    await waitFor(() => expect(result.current.doc?.nodes).toEqual([{ type: "text", value: "new", tone: "default", size: "md" }]));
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
