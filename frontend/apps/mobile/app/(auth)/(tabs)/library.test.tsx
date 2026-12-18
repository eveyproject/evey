import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import React from "react";

// A failed library fetch used to state "loading failed" and stop there: this
// screen carried its own inline copy of the failure block, and that copy had
// no retry at all. The whole library list was then unreachable until the app
// was killed and relaunched.

vi.mock("react-native", () => ({
  View: ({ children, ...p }: any) => React.createElement("div", p, children),
  Text: ({ children, ...p }: any) => React.createElement("span", p, children),
  FlatList: ({ data, renderItem, keyExtractor, ListEmptyComponent }: any) =>
    React.createElement(
      "div",
      { "data-testid": "library-list" },
      (data ?? []).length === 0
        ? ListEmptyComponent ?? null
        : data.map((item: any) =>
            React.createElement(React.Fragment, { key: keyExtractor(item) }, renderItem({ item })),
          ),
    ),
  TouchableOpacity: ({ children, onPress, ...p }: any) =>
    React.createElement("button", { onClick: onPress, ...p }, children),
  Pressable: ({ children, onPress, accessibilityLabel, ...p }: any) =>
    React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel, ...p }, children),
  ActivityIndicator: (p: any) => React.createElement("div", { "data-testid": "spinner", ...p }),
  StyleSheet: { create: (s: any) => s },
}));

const { pushMock } = vi.hoisted(() => ({ pushMock: vi.fn() }));
vi.mock("expo-router", () => ({
  useRouter: () => ({ push: pushMock }),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, opts?: { count?: number }) => (opts?.count !== undefined ? `${key}:${opts.count}` : key),
  }),
}));

vi.mock("../../../src/providers/ThemeProvider", () => ({
  useTheme: () => ({
    colors: { bg: "#000", text: "#fff", textMuted: "#888", accent: "#f00", surface: "#111", surfaceRaised: "#222" },
    radii: { sm: 4, md: 8 },
    spacing: { md: 8, xl: 16 },
  }),
}));

let librariesState: { data?: { libraries: unknown[] }; isLoading: boolean; isError: boolean; refetch: () => void };

const listMediaItems = vi.fn(() => ({ data: undefined }));

vi.mock("@evey/api", async (importOriginal) => ({
  useLibraryServiceListLibraries: () => librariesState,
  useLibraryServiceListMediaItems: () => listMediaItems(),
  // The real rule: which library types have their own screen, and so no
  // media_items count.
  hasMediaItemCount: (await importOriginal<typeof import("@evey/api")>()).hasMediaItemCount,
  dedicatedRouteFor: (await importOriginal<typeof import("@evey/api")>()).dedicatedRouteFor,
}));

import LibraryScreen from "./library";

beforeEach(() => {
  vi.clearAllMocks();
  librariesState = { data: { libraries: [] }, isLoading: false, isError: false, refetch: vi.fn() };
});

describe("LibraryScreen - a failed fetch must be recoverable", () => {
  it("offers a retry that re-runs the request when the fetch fails", () => {
    const refetch = vi.fn();
    librariesState = { data: undefined, isLoading: false, isError: true, refetch };

    render(<LibraryScreen />);

    expect(screen.getByText("common.loadError")).toBeTruthy();
    // The point of the test: the message alone is a dead end.
    fireEvent.click(screen.getByLabelText("common.retry"));
    expect(refetch).toHaveBeenCalledOnce();
  });

  it("shows the spinner while loading, neither the failure nor the list", () => {
    librariesState = { data: undefined, isLoading: true, isError: false, refetch: vi.fn() };

    render(<LibraryScreen />);

    expect(screen.getByTestId("spinner")).toBeTruthy();
    expect(screen.queryByText("common.loadError")).toBeNull();
  });

  it("renders the libraries once they arrive", () => {
    librariesState = {
      data: { libraries: [{ id: "lib-1", name: "Some Library", type: "LIBRARY_TYPE_MOVIES" }] },
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    };

    render(<LibraryScreen />);

    expect(screen.getByText("Some Library")).toBeTruthy();
    expect(screen.queryByText("common.loadError")).toBeNull();
  });
});

describe("LibraryScreen - item counts", () => {
  function showLibraries(libraries: unknown[]) {
    librariesState = { data: { libraries }, isLoading: false, isError: false, refetch: vi.fn() };
    render(<LibraryScreen />);
  }

  it("reads each card's count off the library list, with no request per library", () => {
    showLibraries([
      { id: "lib-1", name: "Films", type: "LIBRARY_TYPE_MOVIES", itemCount: 42 },
      { id: "lib-2", name: "Series", type: "LIBRARY_TYPE_SHOWS", itemCount: 0 },
    ]);

    expect(screen.getByText("common.item:42")).toBeTruthy();
    expect(screen.getByText("common.item:0")).toBeTruthy();
    // One ListMediaItems per card is what the field replaced.
    expect(listMediaItems).not.toHaveBeenCalled();
  });

  it("shows no count for a music or photo library, nor when the server sent none", () => {
    showLibraries([
      { id: "lib-m", name: "Musique", type: "LIBRARY_TYPE_MUSIC", itemCount: 0 },
      { id: "lib-p", name: "Photos", type: "LIBRARY_TYPE_PHOTOS", itemCount: 0 },
      { id: "lib-x", name: "Films", type: "LIBRARY_TYPE_MOVIES" },
    ]);

    expect(screen.queryByText(/^common\.item/)).toBeNull();
  });
});

// A music or photo library opened the media grid first, which then replaced
// itself with the dedicated screen while its own push was still animating.
// react-native-screens on Android throws on that, uncaught, and the app closed:
// a viewer lost it three times in a row trying to reach Musique. The tap now
// goes to the dedicated screen directly.
describe("LibraryScreen - where a tap goes", () => {
  it.each([
    ["LIBRARY_TYPE_MUSIC", "/music"],
    ["LIBRARY_TYPE_PHOTOS", "/photos"],
    ["LIBRARY_TYPE_MOVIES", "/library/lib-1"],
    ["LIBRARY_TYPE_SHOWS", "/library/lib-1"],
  ])("opens a %s library at %s", (type, route) => {
    librariesState = {
      data: { libraries: [{ id: "lib-1", name: "Some Library", type }] },
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    };
    render(<LibraryScreen />);

    fireEvent.click(screen.getByText("Some Library"));

    expect(pushMock).toHaveBeenCalledWith(route);
    expect(pushMock).toHaveBeenCalledTimes(1);
  });
});
