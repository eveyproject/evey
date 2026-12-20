import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import React, { type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("react-native", () => ({
  View: ({ children, testID, accessibilityRole, accessibilityLabel, accessibilityValue }: any) =>
    React.createElement("div", { "data-testid": testID, role: accessibilityRole, "aria-label": accessibilityLabel, "aria-valuenow": accessibilityValue?.now }, children),
  Text: ({ children, testID }: any) => React.createElement("span", { "data-testid": testID }, children),
  Pressable: ({ children, testID, onPress, disabled, accessibilityLabel }: any) =>
    React.createElement(
      "button",
      { type: "button", "data-testid": testID, "aria-label": accessibilityLabel, disabled: !!disabled, onClick: disabled ? undefined : onPress },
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
import { SduiSurface } from "./SduiSurface";
import { EXAMPLES_ON_DISK, exampleServer } from "../../test/sduiExampleServer";

const fetchMock = eveyFetch as ReturnType<typeof vi.fn>;
const pushMock = router.push as unknown as ReturnType<typeof vi.fn>;

function Wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

let server: ReturnType<typeof exampleServer>;
beforeEach(() => {
  vi.clearAllMocks();
  server = exampleServer();
  fetchMock.mockImplementation(server.handle);
});

// The path of a native surface on the phone, on the two reference plugins:
// the document the plugin builds, its validation, the React Native renderer
// (on DOM doubles of its primitives), and a pressed button back to the plugin.
describe.skipIf(!EXAMPLES_ON_DISK)("the example plugins on the phone", () => {
  it("draws the library stats with native views and opens the library from a row", async () => {
    render(<SduiSurface pluginId="plg-stats" slot="library.sidebar" context={{ libraryId: "lib-1" }} />, { wrapper: Wrapper });

    expect(await screen.findByText("Library at a glance")).toBeTruthy();
    expect(screen.getAllByTestId("sdui-panel")).toHaveLength(2);
    expect(screen.getAllByRole("progressbar").map((b) => b.getAttribute("aria-valuenow"))).toEqual(["30", "10", "60"]);
    expect(server.calls[0].params).toEqual({ surface: "mobile", version: 1, libraryId: "lib-1" });

    fireEvent.click(screen.getByLabelText("Films, 30, 30 %"));
    fireEvent.click(screen.getByLabelText("Open this library"));
    expect(pushMock.mock.calls).toEqual([["/library/lib-1"], ["/library/lib-1"]]);
  });

  it("records a verdict and redraws the panel the plugin answers", async () => {
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "media-1" }} />, { wrapper: Wrapper });

    fireEvent.click(await screen.findByLabelText("Not for me"));
    await waitFor(() => expect(screen.getAllByText("Not for you")).toHaveLength(2));
    expect(screen.getByText("Score: 0 / 2")).toBeTruthy();
    expect(server.store.get("note:user-1:profile-1:media-1")).toBe('{"verdict":"dislike","changes":1}');

    fireEvent.click(screen.getByLabelText("Clear my verdict"));
    await waitFor(() => expect(screen.queryByLabelText("Clear my verdict")).toBeNull());

    fireEvent.click(screen.getByLabelText("Search for something else"));
    expect(pushMock).toHaveBeenLastCalledWith("/search");
  });
});

// The weather example on the phone: the sky is the app's own muted video,
// fetched from the Evey server; the city is typed and chosen in a list, for
// a profile and, from the administration, for the server.
describe.skipIf(!EXAMPLES_ON_DISK)("the weather example on the phone", () => {
  beforeEach(() => {
    server = exampleServer(undefined, { weather: true });
    fetchMock.mockImplementation(server.handle);
  });

  it("plays the sky of the moment behind the weather theme's banner, in a taller frame", async () => {
    render(<SduiSurface pluginId="plg-weather" slot="home.section" />, { wrapper: Wrapper });

    expect(await screen.findByText("7°C")).toBeTruthy();
    expect(screen.getByText("PARIS · CLEAR")).toBeTruthy();
    expect(server.calls[0].params).toEqual({ surface: "mobile", version: 1 });

    const videos = screen.getAllByTestId("sdui-video-player");
    expect(videos).toHaveLength(1);
    expect(videos[0].getAttribute("data-src")).toBe("http://evey.test/api/v1/plugins/plg-weather/assets/sky/phone/clear-day.mp4");
    expect(videos[0].getAttribute("data-poster")).toBe("http://evey.test/api/v1/plugins/plg-weather/assets/sky/phone/clear-day.jpg");
    expect(videos[0].getAttribute("data-auth")).toBe("Bearer token");
    // The sun is in the sky: no picture over it.
    expect(screen.queryAllByTestId("sdui-image")).toHaveLength(0);
  });

  it("searches a city in the profile's settings and keeps the one chosen", async () => {
    render(<SduiSurface pluginId="plg-weather" slot="settings.user.appearance" />, { wrapper: Wrapper });
    const field = await screen.findByTestId("sdui-input-field");
    fireEvent.change(field, { target: { value: "Springfield" } });
    fireEvent.click(screen.getByLabelText("Search"));

    const second = await screen.findByLabelText("Springfield, Illinois, United States");
    expect(server.calls.at(-1)).toMatchObject({ method: "POST", params: { surface: "mobile", version: 1 }, data: { name: "search", params: { q: "Springfield" } } });
    fireEvent.click(second);

    expect(await screen.findByText("Springfield - Illinois, United States")).toBeTruthy();
    expect([server.store.get("grant-1/residence.city"), server.store.get("grant-1/residence.region")]).toEqual(["Springfield", "Illinois"]);
    expect(server.config.get("city")).toBe("Paris");
  });

  it("sets the server's default city from the administration", async () => {
    render(<SduiSurface pluginId="plg-weather" slot="admin.plugin.config" />, { wrapper: Wrapper });
    const field = await screen.findByTestId("sdui-input-field");
    fireEvent.change(field, { target: { value: "Springfield" } });
    fireEvent.keyDown(field, { key: "Enter" });
    fireEvent.click(await screen.findByLabelText("Springfield, Missouri, United States"));

    expect(await screen.findByText("Springfield - Missouri, United States")).toBeTruthy();
    expect(Object.fromEntries(server.config)).toMatchObject({ city: "Springfield", region: "Missouri", lat: "37.21533", lon: "-93.29824" });
    // The administrator's own city is untouched; the search kept in their prefs is cleared.
    expect([...server.store].filter(([, v]) => v !== "")).toEqual([]);

    fireEvent.click(screen.getByLabelText("Fahrenheit (°F)"));
    await waitFor(() => expect(server.config.get("units")).toBe("fahrenheit"));
  });
});
