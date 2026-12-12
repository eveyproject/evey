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
  StyleSheet: { create: (s: any) => s, hairlineWidth: 1 },
}));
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
