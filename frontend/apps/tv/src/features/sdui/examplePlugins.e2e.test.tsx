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
  StyleSheet: { create: (s: any) => s, hairlineWidth: 1 },
}));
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
