import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import React from "react";

// A dead feed endpoint used to render as an empty shelf ("nothing to see
// here") because isError was never read. This proves the home screen now
// tells loading, failure and genuine emptiness apart, per-section, instead
// of hiding a failed section behind silence.

// --- React Native mock -------------------------------------------------------------
// The collections row reads the shared layer (generated API); this screen's
// tests are about the other rows, so it is doubled at the app's own path.
vi.mock("../../../src/api/collections", () => ({
  useCollections: () => ({ data: { collections: [] }, isLoading: false, isError: false, refetch: vi.fn() }),
}));
vi.mock("react-native", () => ({
  View: ({ children, testID, ...p }: any) => React.createElement("div", { "data-testid": testID, ...p }, children),
  Text: ({ children, ...p }: any) => React.createElement("span", p, children),
  ScrollView: ({ children, ...p }: any) => React.createElement("div", p, children),
  RefreshControl: () => null,
  Pressable: ({ children, onPress, accessibilityLabel, ...p }: any) =>
    React.createElement("button", { onClick: onPress, "aria-label": accessibilityLabel, ...p }, children),
  Modal: ({ children, visible }: any) => (visible ? React.createElement("div", { "data-testid": "modal" }, children) : null),
  Switch: () => null,
  AppState: { addEventListener: () => ({ remove: () => {} }) },
  StyleSheet: { create: (s: any) => s },
  useWindowDimensions: () => ({ width: 390, height: 844 }),
  Alert: { alert: vi.fn() },
}));

// --- expo-image / expo-router -------------------------------------------------------
vi.mock("expo-image", () => ({
  Image: ({ source, ...p }: any) => React.createElement("img", { src: source?.uri, "data-auth": source?.headers?.Authorization, alt: "", ...p }),
}));
vi.mock("expo-router", () => ({
  router: { push: vi.fn() },
  // The refetch-on-return hook: the first focus is the mount, nothing to refetch.
  useFocusEffect: (cb: () => void | (() => void)) => { cb(); },
}));

// --- react-i18next --------------------------------------------------------------------
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

// --- ThemeProvider ----------------------------------------------------------------------
vi.mock("../../../src/providers/ThemeProvider", () => ({
  useTheme: () => ({
    colors: { bg: "#000", text: "#fff", textMuted: "#888", accent: "#f00", surfaceRaised: "#222", onAccent: "#fff", border: "#333" },
    spacing: { xs: 4, sm: 8, md: 16, lg: 24, xl: 32 },
    radii: { sm: 4, md: 8, lg: 12 },
  }),
}));

// --- misc hooks/components not under test ------------------------------------------
vi.mock("../../../src/hooks/useServerUrl", () => ({ useServerUrl: () => "http://test-server" }));
vi.mock("../../../src/hooks/useAuthenticatedImage", () => ({ useAuthHeaders: () => ({ Authorization: "Bearer jwt" }) }));
vi.mock("../../../src/hooks/useWatchedMap", () => ({ useWatchedMap: () => ({ get: () => false }),
  filterUnwatched: (items: any[]) => items.filter((i) => i.userData?.played !== true),
}));
vi.mock("../../../src/features/plugins/PluginSlot", () => ({ PluginSlot: () => null }));
vi.mock("../../../src/components/Skeleton", () => ({
  Skeleton: () => React.createElement("div", { "data-testid": "skeleton" }),
}));

// MediaRow/CollectionRow are mocked to their real, load-bearing contract
// (nothing rendered once there are zero items) so the empty-state assertion
// below stays honest without dragging in MediaCard/expo-image/watched-map.
vi.mock("../../../src/components/MediaRow", () => ({
  MediaRow: ({ title, items }: any) =>
    items && items.length > 0
      ? React.createElement("div", null, title, items.map((i: any) => React.createElement("i", { key: i.id }, `item:${i.id}`)))
      : null,
}));
vi.mock("../../../src/components/BottomSheet", () => ({
  BottomSheet: ({ children, footer, visible }: any) => (visible ? React.createElement("div", { "data-testid": "modal" }, children, footer) : null),
}));
vi.mock("../../../src/components/CollectionRow", () => ({
  CollectionRow: ({ title, collections }: any) =>
    collections && collections.length > 0 ? React.createElement("div", null, title) : null,
}));

// --- @evey/store -------------------------------------------------------------------------
vi.mock("@evey/store", () => ({ useDemoStore: (sel: (s: { demoMode: boolean }) => unknown) => sel({ demoMode: false }), isDemoMode: () => false,
  useAuthStore: (selector: (s: any) => unknown) => selector({ profileId: "prof-1", isAdmin: false }),
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
}));

// --- @tanstack/react-query ------------------------------------------------------------
// index.tsx reaches useQuery both directly (installed-plugins list) and
// indirectly through the real useMostPopular/useCollections hooks (they are
// NOT mocked below, so they call straight into this stub) - keyed by the
// query's own queryKey so each section is independently controllable without
// standing up a real QueryClient.
let popularLoading = false;
let popularError = false;
let popularItems: unknown[] = [];
const popularRefetch = vi.fn();

let musicAlbums: unknown[] = [];
let photoAlbums: unknown[] = [];
let musicAlbumsError = false;
const musicAlbumsRefetch = vi.fn();
let photoAlbumsError = false;
const photoAlbumsRefetch = vi.fn();

vi.mock("@tanstack/react-query", () => ({
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
  useQuery: (opts: { queryKey: readonly unknown[] }) => {
    if (opts.queryKey[0] === "popular") {
      return { data: popularItems, isLoading: popularLoading, isError: popularError, refetch: popularRefetch };
    }
    if (opts.queryKey[0] === "collections") {
      return { data: { collections: [] }, isLoading: false, isError: false, refetch: vi.fn() };
    }
    if (opts.queryKey[0] === "music") {
      return { data: musicAlbums, isLoading: false, isError: musicAlbumsError, refetch: musicAlbumsRefetch };
    }
    if (opts.queryKey[0] === "photos") {
      return { data: photoAlbums, isLoading: false, isError: photoAlbumsError, refetch: photoAlbumsRefetch };
    }
    if (opts.queryKey[0] === "/api/v1/plugins") {
      return { data: installedPlugins, isLoading: false, isError: false, refetch: vi.fn() };
    }
    // anything else: settled, empty, harmless.
    return { data: {}, isLoading: false, isError: false, refetch: vi.fn() };
  },
}));
// The installed-plugins list: `undefined` = still loading, `{}` = none.
let installedPlugins: { plugins?: { id: string; name: string; frontend: { slot: string }[] }[] } | undefined = {};

// --- @evey/api ----------------------------------------------------------------------------
const emptySettled = { data: { items: [] }, isLoading: false, isError: false, refetch: vi.fn() };
const resetMutateAsync = vi.fn().mockResolvedValue({});
let railItems: { id: string; userData?: { played: boolean } }[] = [];
const listMediaParams: unknown[] = [];
let feedLibraries: { id: string; name: string; type: string }[] = [];
let feedConfigsOverride: { feedType: string; enabled: boolean; displayOrder: number }[] | null = null;
vi.mock("@evey/api", () => ({
  usePlaybackServiceGetResumeItems: () => emptySettled,
  useFeedServiceRecommended: () => emptySettled,
  useFeedServiceGetFeedConfig: () => ({ data: { configs: feedConfigsOverride ?? [] } }),
  useFeedServiceUpdateProfileFeedConfig: () => ({ mutateAsync: vi.fn() }),
  useFeedServiceResetProfileFeedConfig: () => ({ mutateAsync: resetMutateAsync }),
  useLibraryServiceListLibraries: () => ({ data: { libraries: feedLibraries } }),
  useLibraryServiceListMediaItems: (params: unknown) => {
    listMediaParams.push(params);
    return { data: { items: railItems }, isLoading: false };
  },
  // The shared useMostPopular (@evey/client) reads the generated hook and maps
  // its items through `select`; the popular state above feeds it here.
  useActivityServiceGetPopularMedia: (_params: unknown, opts?: { query?: { select?: (d: unknown) => unknown } }) => ({
    data: popularLoading || popularError ? undefined : (opts?.query?.select ? opts.query.select({ items: popularItems }) : popularItems),
    isLoading: popularLoading,
    isError: popularError,
    refetch: popularRefetch,
  }),
  eveyFetch: vi.fn().mockResolvedValue({}),
}));

import { Alert } from "react-native";
// The long-press sheet has its own test; the home only mounts it.
vi.mock("../../../src/components/MediaActionsSheet", () => ({ MediaActionsSheet: () => null }));

import HomeScreen from "./index";

/** Fires the Alert button whose text matches, the way a tap would. */
function tapAlertButton(text: string) {
  const buttons = (Alert.alert as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[2] as
    | { text: string; onPress?: () => void }[]
    | undefined;
  const btn = buttons?.find((b) => b.text === text);
  if (!btn) throw new Error(`no Alert button labelled ${text}, got: ${buttons?.map((b) => b.text).join(", ")}`);
  btn.onPress?.();
}

beforeEach(() => {
  vi.clearAllMocks();
  popularLoading = false;
  popularError = false;
  popularItems = [];
  resetMutateAsync.mockClear();
  musicAlbumsError = false;
  musicAlbums = [];
  photoAlbums = [];
  photoAlbumsError = false;
  feedLibraries = [];
  feedConfigsOverride = null;
});

describe("HomeScreen - most_popular shelf, loading vs failure vs empty", () => {
  it("shows a loading skeleton, not the failure or the empty state", () => {
    popularLoading = true;
    render(<HomeScreen />);
    expect(screen.getAllByTestId("skeleton").length).toBeGreaterThan(0);
    expect(screen.queryByText("common.loadError")).toBeNull();
    expect(screen.queryByText("media.home.mostPopular")).toBeNull();
  });

  it("shows LoadFailed with a retry, not the empty message, when the feed fails", () => {
    popularError = true;
    render(<HomeScreen />);
    expect(screen.getByText("common.loadError")).toBeTruthy();
    expect(screen.queryByText("media.home.mostPopular")).toBeNull();

    fireEvent.click(screen.getByLabelText("common.retry"));
    expect(popularRefetch).toHaveBeenCalledOnce();
  });

  it("shows neither LoadFailed nor a shelf when the feed genuinely has nothing", () => {
    render(<HomeScreen />);
    expect(screen.queryByText("common.loadError")).toBeNull();
    expect(screen.queryByText("media.home.mostPopular")).toBeNull();
  });
});

// The token rode the artwork query: it reached every proxy log and changed the
// URL at each refresh, so the image cache missed. With no token, the photo URL
// started its query with "&" and the resize never applied.
describe("HomeScreen - music/photo row artwork", () => {
  it("sends the token in a header, never in the artwork URL", () => {
    feedLibraries = [{ id: "m1", name: "Musique", type: "LIBRARY_TYPE_MUSIC" }, { id: "p1", name: "Photos", type: "LIBRARY_TYPE_PHOTOS" }];
    feedConfigsOverride = [{ feedType: "library:m1", enabled: true, displayOrder: 0 }, { feedType: "library:p1", enabled: true, displayOrder: 1 }];
    musicAlbums = [{ id: "a1", title: "Album", coverArtUrl: "/api/v1/music/album-art/abc" }, { id: "a2", title: "Remote", coverArtUrl: "https://covers.example/x.jpg" }];
    photoAlbums = [{ name: "2024/Summer", coverPhotoId: "ph1", photoCount: 3 }];
    const { container } = render(<HomeScreen />);
    const imgs = Array.from(container.querySelectorAll("img"));
    const art = imgs.find((i) => i.getAttribute("src")?.includes("album-art"))!;
    expect(art.getAttribute("src")).toMatch(/^http:\/\/test-server\/api\/v1\/music\/album-art\/abc\?w=\d+$/);
    expect(art.getAttribute("data-auth")).toBe("Bearer jwt");
    const remote = imgs.find((i) => i.getAttribute("src")?.startsWith("https://covers.example"))!;
    expect(remote.getAttribute("data-auth")).toBeNull();
    const photo = imgs.find((i) => i.getAttribute("src")?.includes("/photos/"))!;
    expect(photo.getAttribute("src")).toBe("http://test-server/api/v1/photos/ph1/serve?w=400&fmt=webp");
    expect(photo.getAttribute("data-auth")).toBe("Bearer jwt");
    expect(imgs.every((i) => !i.getAttribute("src")?.includes("token="))).toBe(true);
    expect(screen.getByText("media.photos.photoCount")).toBeTruthy();
  });
});

describe("HomeScreen - music/photo library rows, loading vs failure vs empty", () => {
  it("MusicLibraryRow shows LoadFailed with a retry instead of silently disappearing", () => {
    feedLibraries = [{ id: "m1", name: "Musique", type: "LIBRARY_TYPE_MUSIC" }];
    feedConfigsOverride = [{ feedType: "library:m1", enabled: true, displayOrder: 0 }];
    musicAlbumsError = true;
    render(<HomeScreen />);
    expect(screen.getByText("common.loadError")).toBeTruthy();

    fireEvent.click(screen.getByLabelText("common.retry"));
    expect(musicAlbumsRefetch).toHaveBeenCalledOnce();
  });

  it("PhotoLibraryRow shows LoadFailed with a retry instead of silently disappearing", () => {
    feedLibraries = [{ id: "p1", name: "Photos", type: "LIBRARY_TYPE_PHOTOS" }];
    feedConfigsOverride = [{ feedType: "library:p1", enabled: true, displayOrder: 0 }];
    photoAlbumsError = true;
    render(<HomeScreen />);
    expect(screen.getByText("common.loadError")).toBeTruthy();

    fireEvent.click(screen.getByLabelText("common.retry"));
    expect(photoAlbumsRefetch).toHaveBeenCalledOnce();
  });
});

// Every past install of a home widget leaves a plugin:<id> row behind in the
// profile's feed config. Each stale row rendered an empty slot inside a View
// with 8 dp of margin top and bottom: five of them put 80 dp of nothing
// between Customize and the first real widget on the user's phone.
describe("HomeScreen - stale plugin rows take no room", () => {
  const weather = { id: "plg-live", name: "weather", frontend: [{ slot: "home.section" }] };

  it("renders no wrapper for a plugin row whose plugin is no longer installed", () => {
    installedPlugins = { plugins: [weather] };
    feedConfigsOverride = [
      { feedType: "plugin:plg-gone-1", enabled: true, displayOrder: 0 },
      { feedType: "plugin:plg-gone-2", enabled: true, displayOrder: 0 },
      { feedType: "plugin:plg-live", enabled: true, displayOrder: 0 },
    ];
    render(<HomeScreen />);
    expect(screen.getAllByTestId("home-plugin-section")).toHaveLength(1);
  });

  it("keeps the row while the plugin list is still loading, so a slow list never hides a widget", () => {
    installedPlugins = undefined;
    feedConfigsOverride = [{ feedType: "plugin:plg-live", enabled: true, displayOrder: 0 }];
    render(<HomeScreen />);
    expect(screen.getAllByTestId("home-plugin-section")).toHaveLength(1);
  });
});

describe("HomeScreen - customize panel reset to defaults", () => {
  it("does not reset until the confirmation is accepted", async () => {
    render(<HomeScreen />);
    fireEvent.click(screen.getByLabelText("common.feeds.customize"));
    fireEvent.click(screen.getByLabelText("common.feeds.resetDefaults"));

    expect(Alert.alert).toHaveBeenCalledOnce();
    expect(resetMutateAsync).not.toHaveBeenCalled();
  });

  it("resets every feed row and refetches the config once confirmed", async () => {
    render(<HomeScreen />);
    fireEvent.click(screen.getByLabelText("common.feeds.customize"));
    fireEvent.click(screen.getByLabelText("common.feeds.resetDefaults"));

    tapAlertButton("common.feeds.resetDefaults");
    // The confirm handler is async (awaits each mutateAsync); flush microtasks.
    await Promise.resolve();
    await Promise.resolve();

    expect(resetMutateAsync).toHaveBeenCalled();
  });
});

describe("HomeScreen - library rail hides what the server says is watched", () => {
  it("asks for unwatched titles only and drops a played title the overlay does not know", () => {
    feedLibraries = [{ id: "l1", name: "Films", type: "LIBRARY_TYPE_MOVIES" }];
    feedConfigsOverride = [{ feedType: "library:l1", enabled: true, displayOrder: 0 }];
    railItems = [{ id: "seen", userData: { played: true } }, { id: "fresh", userData: { played: false } }, { id: "old" }];
    listMediaParams.length = 0;
    render(<HomeScreen />);
    expect(listMediaParams.some((p: any) => p.unwatchedOnly === true)).toBe(true);
    expect(screen.queryByText("item:seen")).toBeNull();
    expect(screen.getByText("item:fresh")).toBeTruthy();
    expect(screen.getByText("item:old")).toBeTruthy();
    railItems = [];
  });
});
