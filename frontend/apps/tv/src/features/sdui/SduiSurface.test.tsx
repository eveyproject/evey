import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import React, { type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

function flat(style: unknown): Record<string, unknown> {
  if (Array.isArray(style)) return Object.assign({}, ...style.map(flat));
  return style && typeof style === "object" ? (style as Record<string, unknown>) : {};
}

// DOM doubles. Pressable is what the real FocusableCard renders: a button
// that takes the remote's focus (focus/blur) and its OK key (click). The
// focus ring FocusableCard draws is a View carrying the accent colour.
vi.mock("react-native", () => ({
  View: ({ children, testID, style }: any) =>
    React.createElement("div", { "data-testid": testID, "data-ring": flat(style).borderColor === "#f00" && flat(style).position === "absolute" ? "on" : undefined }, children),
  Text: ({ children, testID }: any) => React.createElement("span", { "data-testid": testID }, children),
  Pressable: ({ children, onPress, onFocus, onBlur, disabled, accessibilityLabel, hasTVPreferredFocus, style }: any) =>
    React.createElement(
      "button",
      { type: "button", "aria-label": accessibilityLabel, "data-preferred": hasTVPreferredFocus ? "yes" : undefined, "data-scale": String((flat(style).transform as { scale?: number }[] | undefined)?.[0]?.scale ?? 1), disabled: !!disabled, onClick: disabled ? undefined : onPress, onFocus, onBlur },
      children,
    ),
  Image: ({ testID, source, accessibilityLabel, resizeMode }: any) =>
    React.createElement("img", { "data-testid": testID, src: source?.uri, "data-auth": source?.headers?.Authorization, "data-fit": resizeMode, alt: accessibilityLabel ?? "" }),
  TextInput: ({ testID, value, onChangeText, onSubmitEditing, onFocus, onBlur, editable, placeholder, accessibilityLabel }: any) =>
    React.createElement("input", {
      "data-testid": testID,
      "aria-label": accessibilityLabel,
      value,
      placeholder,
      disabled: editable === false,
      onChange: (e: any) => onChangeText?.(e.target.value),
      onKeyDown: (e: any) => (e.key === "Enter" ? onSubmitEditing?.() : undefined),
      onFocus,
      onBlur,
    }),
  StyleSheet: { create: (s: any) => s, hairlineWidth: 1, absoluteFill: { position: "absolute", top: 0, right: 0, bottom: 0, left: 0 } },
  useWindowDimensions: () => ({ width: 1920, height: 1080 }),
}));
// The background video is the app's own player (SduiVideo.test.tsx); here
// it is a marker carrying what it was asked to play.
vi.mock("./SduiVideo", () => ({
  SduiVideo: ({ source, poster, alt }: any) =>
    React.createElement("div", { "data-testid": "sdui-video-player", "data-src": source.uri, "data-auth": source.headers?.Authorization, "data-poster": poster?.uri, "aria-label": alt }),
}));
vi.mock("../../hooks/useServerUrl", () => ({ useServerUrl: () => "http://evey.test" }));
vi.mock("expo-router", () => ({ router: { push: vi.fn() } }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock("../../providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { text: "#fff", textMuted: "#888", accent: "#f00", success: "#0f0", warning: "#fa0", surface: "#111", surfaceRaised: "#222", border: "#333" } }),
}));
vi.mock("../../lib/liteMode", () => ({ useLiteMode: () => false }));
vi.mock("@evey/store", () => ({ useAuthStore: (sel: (s: Record<string, unknown>) => unknown) => sel({ accessToken: "token" }) }));
vi.mock("@evey/api", () => ({ eveyFetch: vi.fn(), getAdminPluginServiceListPluginsQueryKey: () => ["/api/v1/admin/plugins"] }));

import { router } from "expo-router";
import { eveyFetch } from "@evey/api";
import { SduiSurface, tvSduiNavTarget } from "./SduiSurface";

const fetchMock = eveyFetch as ReturnType<typeof vi.fn>;
const pushMock = router.push as unknown as ReturnType<typeof vi.fn>;

function Wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

const interactive = {
  version: 1,
  nodes: [
    {
      type: "panel",
      title: "Notes",
      children: [
        { type: "text", value: "Seen twice" },
        { type: "table", columns: ["Title", "Year"], rows: [{ cells: ["Alpha", "2020"], to: "/media/m1" }, { cells: ["Beta", "2021"] }] },
        { type: "link", label: "Open library", to: "/library/lib1" },
        { type: "button", label: "Rate 4", action: { type: "invoke", name: "rate", params: { stars: "4" } } },
        { type: "button", label: "Reload", action: { type: "refresh" } },
      ],
    },
  ],
};

beforeEach(() => vi.clearAllMocks());

describe("SduiSurface (television)", () => {
  it("draws the plugin's document with the app's own views, asked as the television", async () => {
    fetchMock.mockResolvedValue(interactive);
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });

    expect(await screen.findByText("Seen twice")).toBeTruthy();
    expect(screen.getByTestId("sdui-panel")).toBeTruthy();
    expect(fetchMock).toHaveBeenCalledWith({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar",
      method: "GET",
      params: { surface: "tv", version: 1, mediaId: "m1" },
      signal: expect.any(AbortSignal),
    });
  });

  it("gives the D-pad one stop per control, in document order, each with a name", async () => {
    fetchMock.mockResolvedValue(interactive);
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" />, { wrapper: Wrapper });
    await screen.findByText("Seen twice");

    const stops = screen.getAllByRole("button");
    expect(stops.map((s) => s.getAttribute("aria-label"))).toEqual(["Alpha, 2020", "Open library", "Rate 4", "Reload"]);
    // The surface never claims the focus of the screen it sits in.
    expect(stops.some((s) => s.getAttribute("data-preferred") === "yes")).toBe(false);
  });

  it("holds no focus at all when the document has nothing to press", async () => {
    fetchMock.mockResolvedValue({ version: 1, nodes: [{ type: "panel", title: "Read only", children: [{ type: "text", value: "x" }, { type: "kv", pairs: [{ k: "a", v: "b" }] }, { type: "link", label: "dead", to: "https://example.org" }] }] });
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    await screen.findByText("Read only");
    expect(screen.queryAllByRole("button")).toEqual([]);
  });

  it("rings the control the remote sits on, and only that one", async () => {
    fetchMock.mockResolvedValue(interactive);
    const { container } = render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    const link = await screen.findByLabelText("Open library");
    const rate = screen.getByLabelText("Rate 4");
    const rings = () => container.querySelectorAll('[data-ring="on"]');

    expect(rings()).toHaveLength(0);
    fireEvent.focus(link);
    expect(rings()).toHaveLength(1);
    expect(link.querySelector('[data-ring="on"]')).not.toBeNull();
    // Down: the focus leaves the link for the next control.
    fireEvent.blur(link);
    fireEvent.focus(rate);
    expect(rings()).toHaveLength(1);
    expect(rate.querySelector('[data-ring="on"]')).not.toBeNull();
  });

  it("keeps a focused control at its own size, inside the panel that clips it", async () => {
    fetchMock.mockResolvedValue(interactive);
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    const link = await screen.findByLabelText("Open library");
    fireEvent.focus(link);
    expect(link.getAttribute("data-scale")).toBe("1");
  });

  it("opens the title of a row and the library of a link on OK", async () => {
    fetchMock.mockResolvedValue(interactive);
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    fireEvent.click(await screen.findByLabelText("Alpha, 2020"));
    fireEvent.click(screen.getByLabelText("Open library"));
    expect(pushMock.mock.calls).toEqual([["/media/m1"], ["/library/lib1"]]);
  });

  it("hands an invoke button to the plugin on OK and draws the document it answers", async () => {
    fetchMock.mockResolvedValueOnce(interactive);
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });
    const rate = await screen.findByLabelText("Rate 4");

    fetchMock.mockResolvedValueOnce({ version: 1, nodes: [{ type: "text", value: "4 stars" }, { type: "button", label: "Undo", action: { type: "invoke", name: "undo" } }] });
    fireEvent.click(rate);

    expect(await screen.findByText("4 stars")).toBeTruthy();
    expect(fetchMock).toHaveBeenLastCalledWith({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar/actions",
      method: "POST",
      params: { surface: "tv", version: 1, mediaId: "m1" },
      data: { name: "rate", params: { stars: "4" } },
      signal: expect.any(AbortSignal),
    });
    // The new document's control is a stop of its own.
    expect(screen.getAllByRole("button").map((s) => s.getAttribute("aria-label"))).toEqual(["Undo"]);
  });

  it("asks again on a refresh button", async () => {
    fetchMock.mockResolvedValueOnce(interactive);
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    const reload = await screen.findByLabelText("Reload");
    fetchMock.mockResolvedValueOnce({ version: 1, nodes: [{ type: "text", value: "fresh" }] });
    fireEvent.click(reload);
    expect(await screen.findByText("fresh")).toBeTruthy();
  });

  it("keeps a button whose action it does not understand out of reach of OK", async () => {
    fetchMock.mockResolvedValue({ version: 1, nodes: [{ type: "button", label: "Open site", action: { type: "open", url: "https://example.org" } }] });
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    const button = (await screen.findByLabelText("Open site")) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(pushMock).not.toHaveBeenCalled();
  });

  it("says so when the plugin does not answer", async () => {
    fetchMock.mockRejectedValue(new Error("504"));
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    expect(await screen.findByText("admin.plugin.frontLoadError")).toBeTruthy();
  });

  it("takes no room when the plugin has nothing to show", async () => {
    fetchMock.mockResolvedValue({ version: 1, nodes: [] });
    const { container } = render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    await waitFor(() => expect(container.innerHTML).toBe(""));
  });
});

describe("tvSduiNavTarget", () => {
  it("leads to the screens this app has under a document's path", () => {
    expect(tvSduiNavTarget("/media/m-1")).toBe("/media/m-1");
    expect(tvSduiNavTarget("/library/lib_1")).toBe("/library/lib_1");
    expect(tvSduiNavTarget("/player/m1")).toBe("/player/m1");
    expect(tvSduiNavTarget("/home")).toBe("/(auth)/(tabs)");
    expect(tvSduiNavTarget("/search")).toBe("/(auth)/(tabs)/search");
    expect(tvSduiNavTarget("/settings")).toBe("/(auth)/(tabs)/settings");
  });

  it("goes nowhere rather than guess", () => {
    for (const path of ["/settings/plugins/x", "/media/a/b", "/media/", "/admin", "https://example.org", "/library/lib1?x=1", ""]) {
      expect(tvSduiNavTarget(path), path).toBeNull();
    }
  });
});

describe("SduiSurface (television): when something does not answer", () => {
  const rateable = { version: 1, nodes: [{ type: "text", value: "0 stars" }, { type: "button", label: "Rate 4", action: { type: "invoke", name: "rate", params: { stars: "4" } } }] };

  it("keeps the document and says, in one quiet line, that the action did not go through", async () => {
    fetchMock.mockResolvedValueOnce(rateable);
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });
    const button = await screen.findByLabelText("Rate 4");
    expect(screen.queryByTestId("sdui-surface-notice")).toBeNull();
    // The line's room is there before there is anything to say: a surface
    // that grew under the remote would move the page and drop the focus.
    const room = screen.getByTestId("sdui-surface-notice-line");

    fetchMock.mockRejectedValueOnce(Object.assign(new Error("504"), { httpStatus: 504 }));
    fireEvent.click(button);

    const notice = await screen.findByTestId("sdui-surface-notice");
    expect(room.contains(notice)).toBe(true);
    expect(screen.getByTestId("sdui-surface-notice-line")).toBe(room);
    expect(notice.textContent).toBe("admin.plugin.sduiActionFailed");
    expect(screen.getByText("0 stars")).toBeTruthy();
    expect(screen.queryByText("admin.plugin.frontLoadError")).toBeNull();

    // The next press that goes through takes the line away.
    fetchMock.mockResolvedValueOnce({ version: 1, nodes: [{ type: "text", value: "4 stars" }] });
    fireEvent.click(await screen.findByLabelText("Rate 4"));
    expect(await screen.findByText("4 stars")).toBeTruthy();
    expect(screen.queryByTestId("sdui-surface-notice")).toBeNull();
  });

  it("draws nothing, and no error, for a surface the server says is not there", async () => {
    fetchMock.mockRejectedValue(Object.assign(new Error("not found"), { httpStatus: 404 }));
    const { container } = render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "hidden" }} />, { wrapper: Wrapper });
    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 50));
    expect(container.textContent).toBe("");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
