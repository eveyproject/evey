import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import React, { type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

// DOM doubles of the primitives the surface and the shared renderer draw with.
vi.mock("react-native", () => ({
  View: ({ children, testID }: any) => React.createElement("div", { "data-testid": testID }, children),
  Text: ({ children, testID }: any) => React.createElement("span", { "data-testid": testID }, children),
  Pressable: ({ children, testID, onPress, disabled, accessibilityLabel, accessibilityRole }: any) =>
    React.createElement(
      "button",
      { type: "button", "data-testid": testID, "data-role": accessibilityRole, "aria-label": accessibilityLabel, disabled: !!disabled, onClick: disabled ? undefined : onPress },
      typeof children === "function" ? children({ pressed: false }) : children,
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
  useWindowDimensions: () => ({ width: 390, height: 844 }),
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
vi.mock("@evey/store", () => ({ useAuthStore: (sel: (s: Record<string, unknown>) => unknown) => sel({ accessToken: "token" }) }));
vi.mock("@evey/api", () => ({ eveyFetch: vi.fn(), getAdminPluginServiceListPluginsQueryKey: () => ["/api/v1/admin/plugins"] }));

import { router } from "expo-router";
import { eveyFetch } from "@evey/api";
import { SduiSurface, mobileSduiNavTarget } from "./SduiSurface";

const fetchMock = eveyFetch as ReturnType<typeof vi.fn>;
const pushMock = router.push as unknown as ReturnType<typeof vi.fn>;

function Wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

beforeEach(() => vi.clearAllMocks());

describe("SduiSurface (phone)", () => {
  it("draws the plugin's document with the app's own views, asked as the phone", async () => {
    fetchMock.mockResolvedValue({ version: 1, nodes: [{ type: "panel", title: "Notes", children: [{ type: "text", value: "Seen twice" }] }] });
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });

    expect(await screen.findByText("Seen twice")).toBeTruthy();
    expect(screen.getByTestId("sdui-surface")).toBeTruthy();
    expect(screen.getByTestId("sdui-panel")).toBeTruthy();
    expect(fetchMock).toHaveBeenCalledWith({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar",
      method: "GET",
      params: { surface: "mobile", version: 1, mediaId: "m1" },
      signal: expect.any(AbortSignal),
    });
  });

  it("takes no room when the plugin has nothing to show", async () => {
    fetchMock.mockResolvedValue({ version: 1, nodes: [] });
    const { container } = render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    await waitFor(() => expect(container.innerHTML).toBe(""));
  });

  it("says so when the plugin does not answer, but never over a playing video", async () => {
    fetchMock.mockRejectedValue(new Error("504"));
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });
    expect((await screen.findByTestId("sdui-surface-error")).textContent).toBe("admin.plugin.frontLoadError");

    const overlay = render(<SduiSurface pluginId="plg-notes" slot="player.overlay" />, { wrapper: Wrapper });
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    expect(overlay.container.innerHTML).toBe("");
  });

  it("pushes a link's route, as a link to the screen reader", async () => {
    fetchMock.mockResolvedValue({ version: 1, nodes: [{ type: "link", label: "Open", to: "/media/m2" }, { type: "link", label: "Home", to: "/home" }] });
    render(<SduiSurface pluginId="plg-notes" slot="home.section" />, { wrapper: Wrapper });

    const open = await screen.findByLabelText("Open");
    expect(open.getAttribute("data-role")).toBe("link");
    fireEvent.click(open);
    fireEvent.click(screen.getByLabelText("Home"));
    expect(pushMock.mock.calls).toEqual([["/media/m2"], ["/"]]);
  });

  it("presses an invoke button and shows the document the plugin answers", async () => {
    fetchMock.mockResolvedValueOnce({ version: 1, nodes: [{ type: "button", label: "Rate 4", action: { type: "invoke", name: "rate", params: { stars: "4" } } }] });
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });
    const button = await screen.findByLabelText("Rate 4");
    expect(button.getAttribute("data-role")).toBe("button");

    fetchMock.mockResolvedValueOnce({ version: 1, nodes: [{ type: "text", value: "4 stars" }] });
    fireEvent.click(button);

    expect(await screen.findByText("4 stars")).toBeTruthy();
    expect(fetchMock).toHaveBeenLastCalledWith({
      url: "/api/v1/plugins/plg-notes/sdui/media.detail.sidebar/actions",
      method: "POST",
      params: { surface: "mobile", version: 1, mediaId: "m1" },
      data: { name: "rate", params: { stars: "4" } },
      signal: expect.any(AbortSignal),
    });
  });

  it("maps the web's home path to this app's home, and keeps the others", () => {
    expect(mobileSduiNavTarget("/home")).toBe("/");
    expect(mobileSduiNavTarget("/media/m1")).toBe("/media/m1");
    expect(mobileSduiNavTarget("/library/lib1")).toBe("/library/lib1");
    expect(mobileSduiNavTarget("/search")).toBe("/search");
  });
});

describe("SduiSurface (phone): when something does not answer", () => {
  const rateable = { version: 1, nodes: [{ type: "text", value: "0 stars" }, { type: "button", label: "Rate 4", action: { type: "invoke", name: "rate", params: { stars: "4" } } }] };

  it("keeps the document and says, in one quiet line, that the action did not go through", async () => {
    fetchMock.mockResolvedValueOnce(rateable);
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "m1" }} />, { wrapper: Wrapper });
    const button = await screen.findByLabelText("Rate 4");
    expect(screen.queryByTestId("sdui-surface-notice")).toBeNull();

    fetchMock.mockRejectedValueOnce(Object.assign(new Error("504"), { httpStatus: 504 }));
    fireEvent.click(button);

    const notice = await screen.findByTestId("sdui-surface-notice");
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
