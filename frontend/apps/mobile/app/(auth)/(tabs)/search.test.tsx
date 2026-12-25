import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import React from "react";

vi.mock("react-native", () => ({
  Platform: { OS: "android" },
  Keyboard: { addListener: () => ({ remove: () => {} }) },
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  TextInput: ({ accessibilityLabel }: any) => React.createElement("input", { "aria-label": accessibilityLabel }),
  ScrollView: ({ children }: any) => React.createElement("div", null, children),
  ActivityIndicator: () => null,
  Pressable: ({ children, onPress, accessibilityLabel }: any) => React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel }, children),
  TouchableOpacity: ({ children, onPress, accessibilityLabel }: any) => React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel }, children),
  FlatList: ({ data, renderItem, ListHeaderComponent, ListEmptyComponent }: any) =>
    React.createElement("div", { "data-testid": "list" }, ListHeaderComponent, data.length ? data.map((item: any) => React.createElement("div", { key: item.id }, renderItem({ item }))) : ListEmptyComponent),
  StyleSheet: { create: (s: any) => s, hairlineWidth: 1 },
}));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: () => null }));
vi.mock("expo-image", () => ({ Image: () => null }));
vi.mock("../../../src/components/Skeleton", () => ({ Skeleton: () => null }));
const route = vi.hoisted(() => ({ params: {} as Record<string, string>, setParams: vi.fn(), push: vi.fn() }));
vi.mock("expo-router", () => ({
  useRouter: () => route,
  useLocalSearchParams: () => route.params,
}));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("expo-secure-store", () => ({ getItem: () => JSON.stringify(["older"]), setItem: vi.fn() }));
vi.mock("../../../src/providers/ThemeProvider", () => ({ useTheme: () => ({ colors: {}, radii: {}, spacing: {} }) }));
vi.mock("../../../src/hooks/useServerUrl", () => ({ useServerUrl: () => "" }));
vi.mock("../../../src/hooks/useAuthenticatedImage", () => ({ useAuthHeaders: () => undefined }));
vi.mock("../../../src/hooks/useAllGenres", () => ({ useAllGenres: () => ({ data: [] }) }));
vi.mock("../../../src/stores/musicQueue", () => ({ useMusicQueueStore: () => vi.fn() }));
vi.mock("../../../src/components/music/musicSource", () => ({ searchTrackMusicSource: vi.fn() }));
const api = vi.hoisted(() => ({ items: [] as unknown[], media: vi.fn(), music: vi.fn() }));
vi.mock("@evey/api", () => ({
  displayTitle: (i: { title: string }) => i.title,
  useLibraryServiceSearchMedia: (req: unknown, o: { query: { enabled: boolean } }) => { api.media(req, o.query.enabled); return { data: { items: api.items }, isLoading: false, isError: false, refetch: vi.fn() }; },
  useMusicServiceSearchMusic: (req: unknown, o: { query: { enabled: boolean } }) => { api.music(req, o.query.enabled); return { data: { tracks: [] }, isLoading: false, isError: false, refetch: vi.fn() }; },
}));

import SearchScreen from "./search";

beforeEach(() => {
  vi.clearAllMocks();
  route.params = { q: " avatar " };
  api.items = [{ id: "m1", title: "Avatar", year: 2009, type: "MEDIA_ITEM_TYPE_MOVIE" }];
});

describe("Search page", () => {
  it("searches the query of the route and names the type in the viewer's language", () => {
    render(<SearchScreen />);
    expect(api.media).toHaveBeenCalledWith(expect.objectContaining({ query: "avatar" }), true);
    expect(screen.getByText("2009 · media.itemType.movie")).toBeTruthy();
    expect(screen.queryByLabelText("media.search.placeholder")).toBeNull();
  });

  it("scrolls the open filters with the results", () => {
    render(<SearchScreen />);
    fireEvent.click(screen.getByText("media.search.filters"));
    const list = screen.getByTestId("list");
    expect(list.contains(screen.getByLabelText("media.search.fromYear"))).toBe(true);
    expect(list.contains(screen.getByText("Avatar"))).toBe(true);
  });

  it("says that nothing was found inside the same list", () => {
    api.items = [];
    render(<SearchScreen />);
    expect(screen.getByTestId("list").textContent).toContain("media.search.noResultsFor");
  });

  it("follows the kind of the route, and offers past queries when there is none", () => {
    route.params = { q: "queen", kind: "music" };
    const { rerender } = render(<SearchScreen />);
    expect(api.music).toHaveBeenLastCalledWith(expect.objectContaining({ query: "queen" }), true);
    route.params = {};
    rerender(<SearchScreen />);
    fireEvent.click(screen.getByText("older"));
    expect(route.setParams).toHaveBeenCalledWith({ q: "older" });
  });
});
