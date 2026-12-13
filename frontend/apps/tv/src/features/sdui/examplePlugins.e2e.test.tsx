import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import React, { type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

// Pressable is what the real FocusableCard renders: a stop of the remote's
// focus (focus/blur) that OK presses (click).
vi.mock("react-native", () => ({
  View: ({ children, testID, accessibilityRole, accessibilityValue }: any) =>
    React.createElement("div", { "data-testid": testID, role: accessibilityRole, "aria-valuenow": accessibilityValue?.now }, children),
  Text: ({ children, testID }: any) => React.createElement("span", { "data-testid": testID }, children),
  Pressable: ({ children, onPress, onFocus, onBlur, disabled, accessibilityLabel }: any) =>
    React.createElement("button", { type: "button", "aria-label": accessibilityLabel, disabled: !!disabled, onClick: disabled ? undefined : onPress, onFocus, onBlur }, children),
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
import { SduiSurface } from "./SduiSurface";
import { EXAMPLES_ON_DISK, exampleServer } from "../../test/sduiExampleServer";

const fetchMock = eveyFetch as ReturnType<typeof vi.fn>;
const pushMock = router.push as unknown as ReturnType<typeof vi.fn>;

function Wrapper({ children }: { children: ReactNode }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

const stops = () => screen.getAllByRole("button").map((b) => b.getAttribute("aria-label"));

let server: ReturnType<typeof exampleServer>;
beforeEach(() => {
  vi.clearAllMocks();
  server = exampleServer();
  fetchMock.mockImplementation(server.handle);
});

// The path of a native surface on the television, on the two reference
// plugins: the document the plugin builds, its validation, the React Native
// renderer with the app's focusable cards, and OK on a button back to the
// plugin. The remote is played as focus, blur and press on each stop.
describe.skipIf(!EXAMPLES_ON_DISK)("the example plugins on the television", () => {
  it("draws the home stats with one stop for the remote: its link", async () => {
    render(<SduiSurface pluginId="plg-stats" slot="home.section" />, { wrapper: Wrapper });

    expect(await screen.findByText("Library at a glance")).toBeTruthy();
    expect(screen.getAllByRole("progressbar")).toHaveLength(3);
    expect(server.calls[0].params).toEqual({ surface: "tv", version: 1 });
    // Without a library on screen the rows lead nowhere: they are not stops.
    expect(stops()).toEqual(["Search the library"]);

    fireEvent.click(screen.getByLabelText("Search the library"));
    expect(pushMock).toHaveBeenCalledWith("/(auth)/(tabs)/search");
  });

  it("makes each row of a library's stats a stop that opens the library", async () => {
    render(<SduiSurface pluginId="plg-stats" slot="library.sidebar" context={{ libraryId: "lib-1" }} />, { wrapper: Wrapper });
    await screen.findByText("This library");

    expect(stops()).toEqual(["Films, 30, 30 %", "Series, 10, 10 %", "Episodes, 60, 60 %", "Open this library"]);
    fireEvent.click(screen.getByLabelText("Series, 10, 10 %"));
    expect(pushMock).toHaveBeenCalledWith("/library/lib-1");
  });

  it("walks the verdict buttons with the remote, presses OK and gets the plugin's new panel", async () => {
    render(<SduiSurface pluginId="plg-notes" slot="media.detail.sidebar" context={{ mediaId: "media-1" }} />, { wrapper: Wrapper });
    await screen.findByText("Your verdict");
    expect(stops()).toEqual(["I liked it", "Not for me", "Reload", "Search for something else"]);

    // Down once, then OK on "Not for me".
    fireEvent.focus(screen.getByLabelText("I liked it"));
    fireEvent.blur(screen.getByLabelText("I liked it"));
    fireEvent.focus(screen.getByLabelText("Not for me"));
    fireEvent.click(screen.getByLabelText("Not for me"));

    await waitFor(() => expect(screen.getAllByText("Not for you")).toHaveLength(2));
    expect(server.calls.at(-1)).toMatchObject({
      method: "POST",
      params: { surface: "tv", version: 1, mediaId: "media-1" },
      data: { name: "verdict", params: { value: "dislike" } },
    });
    // The answered panel has one more stop, in the plugin's order.
    expect(stops()).toEqual(["I liked it", "Not for me", "Clear my verdict", "Reload", "Search for something else"]);
    expect(screen.getByText("Score: 0 / 2")).toBeTruthy();
  });
});

// The weather example on the television: the sky is the app's own muted
// video, fetched from the Evey server; the city is typed with the remote's
// keyboard and chosen in a list, one stop per result.
describe.skipIf(!EXAMPLES_ON_DISK)("the weather example on the television", () => {
  beforeEach(() => {
    server = exampleServer(undefined, { weather: true });
    fetchMock.mockImplementation(server.handle);
  });

  it("plays the sky of the moment behind the figures, the sun in its corner", async () => {
    render(<SduiSurface pluginId="plg-weather" slot="home.section" />, { wrapper: Wrapper });

    expect(await screen.findByText("7 °C")).toBeTruthy();
    expect(screen.getByText("Paris")).toBeTruthy();
    expect(screen.getByText("Clear - Feels like 5°")).toBeTruthy();
    expect(server.calls[0].params).toEqual({ surface: "tv", version: 1 });

    // One video, the sky right now, asked from the Evey server as the viewer.
    const videos = screen.getAllByTestId("sdui-video-player");
    expect(videos).toHaveLength(1);
    expect(videos[0].getAttribute("data-src")).toBe("http://evey.test/api/v1/plugins/plg-weather/assets/sky/clear-day.mp4");
    expect(videos[0].getAttribute("data-poster")).toBe("http://evey.test/api/v1/plugins/plg-weather/assets/sky/clear-day.jpg");
    expect(videos[0].getAttribute("data-auth")).toBe("Bearer token");

    const pictures = screen.getAllByTestId("sdui-image").map((i) => [i.getAttribute("src"), i.getAttribute("alt")]);
    expect(pictures).toEqual([
      ["http://evey.test/api/v1/plugins/plg-weather/assets/sun.png", "Sun"],
      ["http://evey.test/api/v1/plugins/plg-weather/assets/sun-photo.jpg?v=bundled", "The sun today"],
    ]);
    // The sky takes no stop from the remote: the only one is the refresh.
    expect(stops()).toEqual(["Refresh"]);
  });

  it("types a city with the remote, walks the results and keeps the one chosen", async () => {
    render(<SduiSurface pluginId="plg-weather" slot="settings.user.appearance" />, { wrapper: Wrapper });
    const field = (await screen.findByTestId("sdui-input-field")) as HTMLInputElement;
    expect(field.getAttribute("aria-label")).toBe("Change city");
    // The remote's stops, in the plugin's order: the field is one of its own.
    expect(stops()).toEqual(["Search", "Server default, Celsius (°C)", "Celsius (°C)", "Fahrenheit (°F)"]);

    // OK on the field opens the keyboard; its search key sends what was typed.
    fireEvent.focus(field);
    fireEvent.change(field, { target: { value: "Springfield" } });
    fireEvent.keyDown(field, { key: "Enter" });

    await screen.findByLabelText("Springfield, Illinois, United States");
    expect(server.calls.at(-1)).toMatchObject({
      url: "/api/v1/plugins/plg-weather/sdui/settings.user.appearance/actions",
      method: "POST",
      params: { surface: "tv", version: 1 },
      data: { name: "search", params: { q: "Springfield" } },
    });
    expect(stops()).toEqual([
      "Search",
      "Springfield, Missouri, United States",
      "Springfield, Illinois, United States",
      "Server default, Celsius (°C)",
      "Celsius (°C)",
      "Fahrenheit (°F)",
    ]);

    // Down to the second result, then OK.
    fireEvent.focus(screen.getByLabelText("Springfield, Missouri, United States"));
    fireEvent.blur(screen.getByLabelText("Springfield, Missouri, United States"));
    fireEvent.focus(screen.getByLabelText("Springfield, Illinois, United States"));
    fireEvent.click(screen.getByLabelText("Springfield, Illinois, United States"));

    expect(await screen.findByText("Springfield - Illinois, United States")).toBeTruthy();
    expect(JSON.parse(server.store.get("place:profile-1") ?? "null")).toMatchObject({ name: "Springfield", admin1: "Illinois" });
    expect(server.config.get("city")).toBe("Paris");
    expect(stops()).toEqual(["Search", "Use the server's default city", "Server default, Celsius (°C)", "Celsius (°C)", "Fahrenheit (°F)"]);
  });

  it("sends the search from the Search stop too, and changes the unit with OK", async () => {
    render(<SduiSurface pluginId="plg-weather" slot="settings.user.appearance" />, { wrapper: Wrapper });
    const field = await screen.findByTestId("sdui-input-field");
    fireEvent.change(field, { target: { value: "Springfield" } });
    fireEvent.click(screen.getByLabelText("Search"));
    await screen.findByLabelText("Springfield, Missouri, United States");

    fireEvent.click(screen.getByLabelText("Fahrenheit (°F)"));
    await waitFor(() => expect(server.store.get("units:profile-1")).toBe("fahrenheit"));
  });
});
