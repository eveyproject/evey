import { describe, it, expect, vi, beforeEach } from "vitest";
// The sections below the first screen render a frame after it (see the
// home); the shelves under test are those, so the frame has passed here.
const firstPaint = vi.hoisted(() => ({ done: true }));
vi.mock("../../../src/hooks/useAfterFirstPaint", () => ({ useAfterFirstPaint: () => firstPaint.done }));
import { render, fireEvent, screen, act } from "@testing-library/react";
import React from "react";
import { DeviceEventEmitter } from "react-native";

// --- React Native mock -----------------------------------------------------
vi.mock("react-native", () => ({
  // The customize panel the home hosts renders inside a Modal.
  Modal: ({ children, visible }: any) => (visible ? children : null),
  View: ({ children, ...p }: any) => React.createElement("div", p, children),
  Text: ({ children, ...p }: any) => React.createElement("span", p, children),
  ScrollView: ({ children, ...p }: any) => React.createElement("div", p, children),
  TVFocusGuideView: ({ children }: any) => React.createElement("div", null, children),
  // The header's Customize button reaches the home through this emitter.
  DeviceEventEmitter: {
    addListener: (name: string, cb: () => void) => {
      (globalThis as any).__eveyListeners = { ...(globalThis as any).__eveyListeners, [name]: cb };
      return { remove: () => {} };
    },
    emit: (name: string) => (globalThis as any).__eveyListeners?.[name]?.(),
  },
  // The home fades in once revealed; the test only needs the wrapper to render.
  Animated: {
    View: ({ children, style: _style, ...p }: any) => React.createElement("div", p, children),
    Value: class { constructor(public v: number) {} },
    timing: () => ({ start: () => {} }),
    sequence: () => ({ start: () => {} }),
    loop: () => ({ start: () => {}, stop: () => {} }),
  },
  useWindowDimensions: () => ({ width: 1200, height: 675, scale: 1.6, fontScale: 1 }),
  ActivityIndicator: (p: any) => React.createElement("div", { "data-testid": "spinner", ...p }),
  // hasTVPreferredFocus is surfaced as a data-* attribute: React silently
  // drops boolean values passed through an unrecognized DOM prop, so passing
  // it through the ...p spread as-is (as other test files do) makes it
  // unobservable in jsdom - a real gap the per-library-row focus tests below
  // need to assert on.
  Pressable: ({ children, onPress, accessibilityLabel, hasTVPreferredFocus, ...p }: any) =>
    React.createElement(
      "button",
      { onClick: onPress, "aria-label": accessibilityLabel, "data-tv-preferred-focus": hasTVPreferredFocus ? "true" : undefined, ...p },
      children,
    ),
  FlatList: ({ data, renderItem, keyExtractor, ListEmptyComponent }: any) => {
    if (!data || data.length === 0) {
      return ListEmptyComponent ? React.createElement(ListEmptyComponent) : null;
    }
    return React.createElement(
      "div",
      null,
      data.map((item: any, index: number) =>
        React.createElement(
          React.Fragment,
          { key: keyExtractor ? keyExtractor(item, index) : index },
          renderItem({ item, index }),
        ),
      ),
    );
  },
  StyleSheet: { create: (s: any) => s, absoluteFillObject: {} },
  AppState: { addEventListener: () => ({ remove: () => {} }) },
}));

// --- expo-image mock ---------------------------------------------------------
// The home now renders an icon on the "Customize" row; the real package pulls
// a native icon set that does not resolve under vitest.
vi.mock("@expo/vector-icons/Ionicons", () => ({
  default: () => null,
}));

// Renders per image url: a card whose props did not change must not re-render.
const imageRenders = new Map<string, number>();
vi.mock("expo-image", () => ({
  Image: (props: any) => {
    const uri = props.source?.uri ?? "";
    imageRenders.set(uri, (imageRenders.get(uri) ?? 0) + 1);
    return React.createElement("img", { alt: "", src: uri });
  },
}));

// --- expo-router mock ---------------------------------------------------------
const pushMock = vi.fn();
// The screen's focus effects are captured so a test can show the home again,
// as coming back from the player or the library does: the tab stays mounted.
const focusEffects = vi.hoisted(() => ({ current: [] as Array<() => unknown> }));
vi.mock("expo-router", () => ({
  router: { push: (...args: unknown[]) => pushMock(...args) },
  useLocalSearchParams: () => routeParams.current,
  useFocusEffect: (cb: () => unknown) => {
    if (!focusEffects.current.includes(cb)) focusEffects.current.push(cb);
  },
}));
const routeParams = vi.hoisted(() => ({ current: {} as Record<string, string> }));

// --- react-i18next mock --------------------------------------------------------
// The per-library row title interpolates {{name}}; render it as "<key>:<name>"
// so tests can assert on a distinct string per library without a real i18next
// instance.
vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, opts?: { name?: string }) => (opts?.name ? `${key}:${opts.name}` : key),
  }),
}));

// --- ThemeProvider mock ---------------------------------------------------------
vi.mock("../../../src/providers/ThemeProvider", () => ({
  useTheme: () => ({
    colors: {
      bg: "#000",
      text: "#fff",
      textMuted: "#888",
      accent: "#f00",
      surface: "#111",
      surfaceRaised: "#222",
      border: "#333",
    },
    radii: { sm: 4, md: 8, lg: 12 },
  }),
}));

// --- hooks mocks ---------------------------------------------------------------
vi.mock("../../../src/hooks/useServerUrl", () => ({
  useServerUrl: () => "http://srv.test",
}));
// One object, as the real hook memoises it on the token.
vi.mock("../../../src/hooks/useAuthenticatedImage", () => {
  const headers = { Authorization: "Bearer TOKEN" };
  return { useAuthHeaders: () => headers };
});

// --- PluginSlot mock -------------------------------------------------------------
vi.mock("../../../src/features/plugins/PluginSlot", () => ({
  PluginSlot: () => null,
}));

// --- ParentalPINModal mock -------------------------------------------------------
// Rendered as a stand-in "Verify" button so tests can simulate a correct PIN
// entry without exercising the real keypad/eveyFetch flow (covered by its
// own component).
vi.mock("../../../src/components/ParentalPINModal", () => ({
  ParentalPINModal: ({ visible, onVerified, onClose }: any) =>
    visible
      ? React.createElement(
          "div",
          { "data-testid": "pin-modal" },
          React.createElement("button", { onClick: onVerified, "aria-label": "verify-pin" }, "verify"),
          React.createElement("button", { onClick: onClose, "aria-label": "cancel-pin" }, "cancel"),
        )
      : null,
}));

// --- useParentalGate mock ---------------------------------------------------------
const needsPinMock = vi.fn(() => false);
vi.mock("../../../src/hooks/useParentalGate", () => ({
  useParentalGate: () => ({ needsPin: needsPinMock, profileId: "prof-1" }),
}));

// --- @tanstack/react-query mock ---------------------------------------------------
// libraryRowResults maps a libraryId to the query result its row should see;
// tests populate it per-library instead of relying on real react-query
// machinery. getLibraryServiceListMediaItemsQueryOptionsMock tags each query
// with the libraryId it was built for (via queryKey) so the useQueries mock
// can look the right result up.
const libraryRowResults = new Map<string, { data?: unknown; isLoading: boolean }>();
const useQueriesMock = vi.fn((opts: { queries: Array<{ queryKey: readonly unknown[] }> }) =>
  opts.queries.map(
    (q) => libraryRowResults.get(q.queryKey[0] as string) ?? { data: { items: [] }, isLoading: false },
  ),
);
vi.mock("@tanstack/react-query", () => ({
  useQueries: (...args: unknown[]) => useQueriesMock(...(args as [{ queries: Array<{ queryKey: readonly unknown[] }> }])),
  // The home lists installed home.section plugins so the customize panel can
  // name them; these tests are about the shelves, not the plugin catalogue.
  useQuery: () => ({ data: { plugins: [] } }),
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
  // A row grown to its configured size keeps its items on screen meanwhile.
  keepPreviousData: (previous: unknown) => previous,
}));

// --- @evey/api mock --------------------------------------------------------------
const resumeMock = vi.fn();
const listMediaItemsMock = vi.fn();
const librariesMock = vi.fn();
const feedConfigMock = vi.fn();
const recommendedMock = vi.fn();
const getLibraryServiceListMediaItemsQueryOptionsMock = vi.fn((params: { libraryId: string }) => ({
  queryKey: [params.libraryId],
}));
const getMusicAlbumsQueryOptionsMock = vi.fn((params: { libraryId: string }) => ({
  queryKey: [params.libraryId],
}));
const getPhotoAlbumsQueryOptionsMock = vi.fn((params: { libraryId: string }) => ({
  queryKey: [params.libraryId],
}));
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useFeedServiceUpdateProfileFeedConfig: () => ({ mutateAsync: vi.fn() }),
  useFeedServiceResetProfileFeedConfig: () => ({ mutateAsync: vi.fn() }),
  eveyFetch: vi.fn().mockResolvedValue({ plugins: [] }),
  usePlaybackServiceGetResumeItems: (...args: unknown[]) => resumeMock(...args),
  useLibraryServiceListMediaItems: (...args: unknown[]) => listMediaItemsMock(...args),
  // Answered by default: the home holds its rows until both have.
  useLibraryServiceListLibraries: (...args: unknown[]) => ({ isFetched: true, ...librariesMock(...args) }),
  useFeedServiceGetFeedConfig: (...args: unknown[]) => ({ isFetched: true, ...feedConfigMock(...args) }),
  useFeedServiceRecommended: (...args: unknown[]) => recommendedMock(...args),
  getLibraryServiceListMediaItemsQueryOptions: (...args: unknown[]) =>
    getLibraryServiceListMediaItemsQueryOptionsMock(
      ...(args as [{ libraryId: string }]),
    ),
  getMusicServiceGetAlbumsQueryOptions: (...args: unknown[]) =>
    getMusicAlbumsQueryOptionsMock(...(args as [{ libraryId: string }])),
  getPhotoServiceListPhotoAlbumsQueryOptions: (...args: unknown[]) =>
    getPhotoAlbumsQueryOptionsMock(...(args as [{ libraryId: string }])),
}));

// --- store / collections / popular mocks -------------------------------------
vi.mock("@evey/store", () => ({
  useAuthStore: (sel: (s: unknown) => unknown) => sel({ profileId: "prof-1", accessToken: "TOKEN" }),
  useDemoStore: (sel: (s: { demoMode: boolean }) => unknown) => sel({ demoMode: false }),
}));
const collectionsMock = vi.fn();
vi.mock("../../../src/api/collections", () => ({
  useCollections: () => collectionsMock(),
}));
const popularMock = vi.fn();
vi.mock("../../../src/hooks/usePopular", () => ({
  useMostPopular: (...args: unknown[]) => popularMock(...args),
}));

import HomeScreen, { homeTopOffset, selectHomeFocusTarget, sizedServerPath } from "./index";

const HERO_ITEM = {
  id: "mi-hero-1",
  title: "Restricted Movie",
  year: 2020,
  genres: ["Drama"],
  officialRating: "R",
};

beforeEach(() => {
  vi.clearAllMocks();
  focusEffects.current = [];
  libraryRowResults.clear();
  needsPinMock.mockReturnValue(false);
  resumeMock.mockReturnValue({ data: { items: [], progress: [] }, isLoading: false });
  listMediaItemsMock.mockReturnValue({ data: { items: [HERO_ITEM] }, isLoading: false });
  // No libraries by default: these tests exercise the transverse rows only.
  librariesMock.mockReturnValue({ data: { libraries: [] }, isLoading: false });
  // No stored config: the screen falls back to the shared default order, which
  // is what a fresh install shows.
  feedConfigMock.mockReturnValue({ data: { configs: [] } });
  recommendedMock.mockReturnValue({ data: { items: [] }, isLoading: false });
  popularMock.mockReturnValue({ data: [], isLoading: false });
  collectionsMock.mockReturnValue({ data: { collections: [] }, isLoading: false });
});

// The hero is gone: the home opens on the first row that has
// something in it, which is also the first thing the eye lands on.
describe("homeTopOffset (the page while the focus sits on the first row)", () => {
  it("stays on the first pixel while the row fits whole on screen", () => {
    expect(homeTopOffset({ y: 330, height: 380 }, 1080)).toBe(0);
  });
  it("does not scroll the widget above to show the empty margin under the row", () => {
    // A TV with the weather banner: the row's box (title, posters, then 32 of
    // margin) ends 9 past the viewport, its posters 23 inside it.
    expect(homeTopOffset({ y: 175, height: 398.75 }, 588.75)).toBe(0);
  });
  it("scrolls just enough for the row's bottom to show under two widgets", () => {
    // Two 320 px widgets above a 380 px row on a 1080 px panel: the row's
    // posters end at 1024 - 32 of margin + 24 of room, past the panel, so the
    // page moves by the overflow.
    expect(homeTopOffset({ y: 644, height: 380 }, 900)).toBe(644 + 380 - 32 + 24 - 900);
  });
  it("keeps 0 while a size is still unknown", () => {
    expect(homeTopOffset(undefined, 900)).toBe(0);
    expect(homeTopOffset({ y: 644, height: 380 }, 0)).toBe(0);
  });
});

describe("selectHomeFocusTarget (initial TV remote focus)", () => {
  it("takes the first non-empty row, in on-screen order", () => {
    expect(selectHomeFocusTarget([false, true, true])).toBe(1);
    expect(selectHomeFocusTarget([true, false, false])).toBe(0);
  });

  it("returns null when nothing is visible so no element claims initial focus", () => {
    expect(selectHomeFocusTarget([false, false, false])).toBeNull();
  });
});

// A music tile asked the server for the full cover; its own resize is `?w=`.
describe("sizedServerPath (home tile art)", () => {
  it("asks a server path at the tile's width, keeping an existing query", () => {
    expect(sizedServerPath("/api/v1/music/albums/a1/art", 300)).toBe("/api/v1/music/albums/a1/art?w=300");
    expect(sizedServerPath("/api/v1/music/albums/a1/art?v=2", 300)).toBe("/api/v1/music/albums/a1/art?v=2&w=300");
  });

  it("leaves a third party's url and a missing one alone", () => {
    expect(sizedServerPath("https://covers.example/a.jpg", 300)).toBe("https://covers.example/a.jpg");
    expect(sizedServerPath(undefined, 300)).toBeUndefined();
  });
});

// Settings opens the home with the panel already up (?customize=1), so
// "reorganise my home" is reachable from where a viewer looks for settings.
describe("HomeScreen customize entry", () => {
  it("opens the customize panel when the route asks for it", () => {
    routeParams.current = { customize: "1" };
    render(<HomeScreen />);
    expect(screen.getByText("media.home.customizeFeed")).toBeTruthy();
    routeParams.current = {};
  });

  it("stays closed otherwise, and the header's Customize button opens it", () => {
    render(<HomeScreen />);
    expect(screen.queryByText("media.home.customizeFeed")).toBeNull();
    act(() => { DeviceEventEmitter.emit("eveyHomeCustomize"); });
    expect(screen.getByText("media.home.customizeFeed")).toBeTruthy();
  });
});

describe("HomeScreen per-library rows", () => {
  beforeEach(() => {
    librariesMock.mockReturnValue({
      data: {
        libraries: [
          { id: "lib-1", name: "Movies", type: "LIBRARY_TYPE_MOVIES" },
          { id: "lib-2", name: "Empty Library", type: "LIBRARY_TYPE_SHOWS" },
        ],
      },
      isLoading: false,
    });
    libraryRowResults.set("lib-1", {
      data: { items: [{ id: "mi-lib1-1", title: "Lib1 Movie" }] },
      isLoading: false,
    });
    libraryRowResults.set("lib-2", { data: { items: [] }, isLoading: false });
  });

  it("renders a row titled after the library, for a library with recent items", () => {
    render(<HomeScreen />);
    expect(screen.getByText("media.home.recentlyAddedInLibrary:Movies")).toBeTruthy();
  });

  it("opens the library from its row title", () => {
    render(<HomeScreen />);
    fireEvent.click(screen.getByLabelText("media.home.recentlyAddedInLibrary:Movies"));
    expect(pushMock).toHaveBeenCalledWith("/library/lib-1");
  });

  it("renders no row (no orphaned title) for a library with no recent items", () => {
    render(<HomeScreen />);
    expect(screen.queryByText("media.home.recentlyAddedInLibrary:Empty Library")).toBeNull();
  });

  it("queries each library's rows scoped to its own id, sorted by date added", () => {
    render(<HomeScreen />);
    expect(getLibraryServiceListMediaItemsQueryOptionsMock).toHaveBeenCalledWith(
      expect.objectContaining({
        libraryId: "lib-1",
        sortField: "MEDIA_SORT_FIELD_DATE_ADDED",
        sortOrder: "SORT_ORDER_DESC",
      }),
    );
    expect(getLibraryServiceListMediaItemsQueryOptionsMock).toHaveBeenCalledWith(
      expect.objectContaining({ libraryId: "lib-2" }),
    );
  });

  it("asks each library row for the titles the profile has not watched", () => {
    render(<HomeScreen />);
    expect(getLibraryServiceListMediaItemsQueryOptionsMock).toHaveBeenCalledWith(
      expect.objectContaining({ libraryId: "lib-1", unwatchedOnly: true }),
    );
  });

  it("keeps the initial D-pad focus coherent: falls through past the static rows to the first non-empty library row", () => {
    resumeMock.mockReturnValue({ data: { items: [], progress: [] }, isLoading: false });
    listMediaItemsMock.mockReturnValue({ data: { items: [] }, isLoading: false }); // hides the hero too
    render(<HomeScreen />);
    const focused = document.querySelector('[data-tv-preferred-focus="true"]');
    expect(focused?.textContent).toContain("Lib1 Movie");
  });
});

// The home used to hardcode three rows plus one per library; the owner asked
// for it to match web/mobile, which means the SERVER decides what
// is on screen and in what order.
describe("HomeScreen feed-config driven rows", () => {
  beforeEach(() => {
    listMediaItemsMock.mockReturnValue({ data: { items: [] }, isLoading: false }); // no hero
    collectionsMock.mockReturnValue({
      data: { collections: [{ id: "col-1", name: "Marvel", posterUrl: "http://srv.test/c.jpg" }] },
      isLoading: false,
    });
    recommendedMock.mockReturnValue({
      data: { items: [{ mediaItemId: "mi-rec", title: "Recommended Film" }] },
      isLoading: false,
    });
    popularMock.mockReturnValue({ data: [{ mediaItemId: "mi-pop", title: "Popular Film" }], isLoading: false });
  });

  it("renders the shelves web and mobile have, which the TV never had", () => {
    render(<HomeScreen />);
    expect(screen.getByText("media.home.collections")).toBeTruthy();
    expect(screen.getByText("media.home.recommendedForYou")).toBeTruthy();
    expect(screen.getByText("media.home.mostPopular")).toBeTruthy();
  });

  it("renders the rows in the order the server configured, not a hardcoded one", () => {
    feedConfigMock.mockReturnValue({
      data: {
        configs: [
          { feedType: "most_popular", enabled: true, displayOrder: 0 },
          { feedType: "collections", enabled: true, displayOrder: 1 },
        ],
      },
    });
    render(<HomeScreen />);
    const titles = Array.from(document.querySelectorAll("span"))
      .map((n) => n.textContent)
      .filter((txt) => txt === "media.home.mostPopular" || txt === "media.home.collections");
    expect(titles).toEqual(["media.home.mostPopular", "media.home.collections"]);
  });

  it("asks a row configured for 50 items for what the screen shows first, so the config arriving refetches nothing", () => {
    feedConfigMock.mockReturnValue({
      data: { configs: [{ feedType: "resume_playback", enabled: true, displayOrder: 0, maxItems: 50 }] },
    });
    render(<HomeScreen />);
    const limits = resumeMock.mock.calls.map((c) => (c[0] as { limit: number }).limit);
    expect(new Set(limits)).toEqual(new Set([20]));
  });

  it("renders only the first screen's sections with the reveal, the rest a frame later", () => {
    firstPaint.done = false;
    try {
      feedConfigMock.mockReturnValue({
        data: {
          configs: [
            { feedType: "most_popular", enabled: true, displayOrder: 0 },
            { feedType: "collections", enabled: true, displayOrder: 1 },
            { feedType: "recommended", enabled: true, displayOrder: 2 },
            { feedType: "resume_playback", enabled: true, displayOrder: 3 },
          ],
        },
      });
      resumeMock.mockReturnValue({ data: { items: [{ id: "r1", title: "Resumed" }], progress: [] }, isLoading: false });
      render(<HomeScreen />);
      expect(screen.getByText("media.home.mostPopular")).toBeTruthy();
      expect(screen.queryByText("Resumed")).toBeNull();
    } finally {
      firstPaint.done = true;
    }
  });

  it("hides a row the server disabled", () => {
    feedConfigMock.mockReturnValue({
      data: {
        configs: [
          { feedType: "collections", enabled: false, displayOrder: 0 },
          { feedType: "most_popular", enabled: true, displayOrder: 1 },
        ],
      },
    });
    render(<HomeScreen />);
    expect(screen.queryByText("media.home.collections")).toBeNull();
    expect(screen.getByText("media.home.mostPopular")).toBeTruthy();
  });

  // The popular endpoint names the type like the feed rails (the enum name):
  // a series card gets the series label and opens the series page.
  it("labels a popular series card and opens the series page", () => {
    popularMock.mockReturnValue({ data: [{ mediaItemId: "mi-show", title: "Popular Show", type: "MEDIA_ITEM_TYPE_SERIES" }], isLoading: false });
    render(<HomeScreen />);
    expect(screen.getByText("media.itemType.series")).toBeTruthy();
    fireEvent.click(screen.getByLabelText("Popular Show"));
    expect(pushMock).toHaveBeenCalledWith("/media/mi-show");
  });

  it("sends a collection card to the collection, not to /media/<id>", () => {
    render(<HomeScreen />);
    fireEvent.click(screen.getByLabelText("Marvel"));
    expect(pushMock).toHaveBeenCalledWith("/(auth)/collections/col-1");
  });

  it("opens every collection from the row title; a row with no page of its own keeps a plain title", () => {
    render(<HomeScreen />);
    fireEvent.click(screen.getByLabelText("media.home.collections"));
    expect(pushMock).toHaveBeenCalledWith("/(auth)/collections");
    expect(screen.queryByLabelText("media.home.mostPopular")).toBeNull();
  });
});

// A music or photo card must not land on the video detail screen - that was
// the reason those libraries had no row at all until the TV grew screens that
// suit them.
describe("HomeScreen music and photo library rows", () => {
  beforeEach(() => {
    listMediaItemsMock.mockReturnValue({ data: { items: [] }, isLoading: false });
    librariesMock.mockReturnValue({
      data: {
        libraries: [
          { id: "lib-mus", name: "Music", type: "LIBRARY_TYPE_MUSIC" },
          { id: "lib-pho", name: "Photos", type: "LIBRARY_TYPE_PHOTOS" },
        ],
      },
      isLoading: false,
    });
    libraryRowResults.set("lib-mus", {
      data: { albums: [{ id: "alb-1", title: "Tone of Grey", artist: "Milo Brass" }] },
      isLoading: false,
    });
    libraryRowResults.set("lib-pho", {
      data: { albums: [{ name: "2024/Holiday", photoCount: 12 }] },
      isLoading: false,
    });
  });

  it("queries albums, not media items, for those libraries", () => {
    render(<HomeScreen />);
    expect(getMusicAlbumsQueryOptionsMock).toHaveBeenCalledWith({ libraryId: "lib-mus" });
    expect(getPhotoAlbumsQueryOptionsMock).toHaveBeenCalledWith({ libraryId: "lib-pho" });
    expect(getLibraryServiceListMediaItemsQueryOptionsMock).not.toHaveBeenCalledWith(
      expect.objectContaining({ libraryId: "lib-mus" }),
    );
  });

  it("sends an album card to the album screen and a photo card to the photos screen", () => {
    render(<HomeScreen />);
    fireEvent.click(screen.getByLabelText("Tone of Grey"));
    // With the library id: the album screen needs both, and a bare id left its
    // query disabled - raw id as the title, "no track found".
    expect(pushMock).toHaveBeenCalledWith("/(auth)/music/album/alb-1?libraryId=lib-mus");
    fireEvent.click(screen.getByLabelText("2024/Holiday"));
    expect(pushMock).toHaveBeenCalledWith("/(auth)/photos");
  });
});

// #4: a row whose fetch failed used to return null, which reads exactly like
// an empty library. It must instead show its title plus a failure block with
// a focusable retry, wired to that row's own refetch.
describe("HomeScreen row failure (#4)", () => {
  it("shows the row title, a failure message and a focusable retry instead of hiding the row", () => {
    const refetch = vi.fn();
    resumeMock.mockReturnValue({ data: { items: [], progress: [] }, isLoading: false, isError: true, refetch });
    render(<HomeScreen />);
    expect(screen.getByText("media.home.continueWatching")).toBeTruthy();
    expect(screen.getByText("common.loadError")).toBeTruthy();
    fireEvent.click(screen.getByLabelText("common.retry"));
    expect(refetch).toHaveBeenCalledTimes(1);
  });

  it("applies the same failure treatment to the collections tile row", () => {
    const refetch = vi.fn();
    listMediaItemsMock.mockReturnValue({ data: { items: [] }, isLoading: false }); // no hero
    collectionsMock.mockReturnValue({ data: undefined, isLoading: false, isError: true, refetch });
    render(<HomeScreen />);
    expect(screen.getByText("media.home.collections")).toBeTruthy();
    expect(screen.getByText("common.loadError")).toBeTruthy();
    fireEvent.click(screen.getByLabelText("common.retry"));
    expect(refetch).toHaveBeenCalledTimes(1);
  });
});

// #5: an empty library (or every feed disabled) used to leave an almost blank
// screen with only the "Customize" row - indistinguishable from a broken page.
describe("HomeScreen empty state (#5)", () => {
  it("renders a focusable empty-library state and gives it the initial focus when nothing else has one", () => {
    listMediaItemsMock.mockReturnValue({ data: { items: [] }, isLoading: false }); // no hero
    render(<HomeScreen />);
    const empty = screen.getByLabelText("media.home.emptyLibrary");
    expect(empty).toBeTruthy();
    expect(empty.getAttribute("data-tv-preferred-focus")).toBe("true");
  });

  it("does not render the empty state once the hero (or any row) has something to show", () => {
    render(<HomeScreen />); // default mocks: hero item present
    expect(screen.queryByLabelText("media.home.emptyLibrary")).toBeNull();
  });
});

// #6: the recommended/popular projections never carry `year`, which left the
// card's subtitle line blank. It must fall back to the localized item type.
describe("HomeScreen card subtitle fallback for cards without a year (#6)", () => {
  it("shows the localized media type instead of a blank subtitle", () => {
    listMediaItemsMock.mockReturnValue({ data: { items: [] }, isLoading: false }); // no hero
    recommendedMock.mockReturnValue({
      data: { items: [{ mediaItemId: "mi-rec", title: "Recommended Film", type: "MEDIA_ITEM_TYPE_MOVIE" }] },
      isLoading: false,
    });
    render(<HomeScreen />);
    expect(screen.getByText("media.itemType.movie")).toBeTruthy();
  });
});

// A film opened from a library and watched for an hour was missing from the
// resume row back on the home: the tab never unmounts, its rows were cached
// for five minutes and nothing re-read them on return - only a title marked
// watched invalidated them. Started from the home the film was already on
// the row, which hid it. The home now re-reads the row each time it is shown.
describe("HomeScreen resume row on return", () => {
  it("re-reads the resume row when the home is shown again, not on its first showing", () => {
    const refetch = vi.fn();
    resumeMock.mockReturnValue({ data: { items: [], progress: [] }, isLoading: false, refetch });
    render(<HomeScreen />);
    act(() => { focusEffects.current.forEach((cb) => cb()); });
    expect(refetch).not.toHaveBeenCalled();
    act(() => { focusEffects.current.forEach((cb) => cb()); });
    expect(refetch).toHaveBeenCalledTimes(1);
  });
});

// The home re-renders on every query that answers; its cards and tiles keep
// their props, so they must not re-render with it.
describe("HomeScreen (TV) card memoisation", () => {
  it("does not re-render the cards and tiles of a row when the home re-renders", () => {
    imageRenders.clear();
    resumeMock.mockReturnValue({
      data: { items: [{ id: "ep-a", title: "A", year: 2001 }, { id: "ep-b", title: "B" }], progress: [] },
      isLoading: false,
      refetch: vi.fn(),
    });
    collectionsMock.mockReturnValue({
      data: { collections: [{ id: "col-1", name: "Saga", posterUrl: "http://srv.test/c.jpg" }] },
      isLoading: false,
    });
    render(<HomeScreen />);
    const before = new Map(imageRenders);
    expect([...before.keys()].some((u) => u.includes("/ep-a/"))).toBe(true);
    expect(before.get("http://srv.test/c.jpg")).toBe(1);
    // The year reaches the memoised card.
    expect(screen.getByText("2001")).toBeTruthy();

    act(() => {
      DeviceEventEmitter.emit("eveyHomeCustomize");
    });

    for (const [uri, n] of before) expect(imageRenders.get(uri)).toBe(n);
  });
});
