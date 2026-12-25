import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import React from "react";

// A manual playlist's rows can be reordered (a swap renumbers every item and
// is sent whole) and removed after a confirmation; a smart one has neither,
// only its rules editor whose save writes the rules; deleting the playlist
// is confirmed by name and goes back; a failed fetch is a retry and an
// absent playlist a plain notice.
const alerts = vi.hoisted(() => ({ last: null as any }));
const dl = vi.hoisted(() => ({ downloadAll: vi.fn(), ids: [] as string[] }));
vi.mock("../../../src/hooks/usePlaylistDownloadAll", () => ({
  usePlaylistDownloadAll: (ids: string[]) => { dl.ids = ids; return { downloadAll: dl.downloadAll, downloading: false }; },
}));
const gate = vi.hoisted(() => ({ needsPin: false }));
vi.mock("../../../src/hooks/useParentalGate", () => ({ useParentalGate: () => ({ needsPinFor: () => gate.needsPin, profileId: "prf-1" }) }));
vi.mock("../../../src/components/ParentalPINModal", () => ({
  ParentalPINModal: ({ visible, onVerified }: any) => (visible ? React.createElement("button", { onClick: onVerified }, "verify-pin") : null),
}));
const getItem = vi.hoisted(() => vi.fn());
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  libraryServiceGetMediaItem: (id: string) => getItem(id),
}));
vi.mock("../../../src/components/SheetFrame", () => ({
  SheetFrame: ({ title, children, footer }: any) => React.createElement("div", null, title, children, footer),
}));
vi.mock("react-native", () => ({
  Platform: { OS: "ios" },
  View: ({ children }: any) => React.createElement("div", null, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  ActivityIndicator: () => React.createElement("div", { "data-testid": "spinner" }),
  FlatList: ({ data, renderItem, keyExtractor, ListEmptyComponent }: any) =>
    React.createElement("div", null, (data ?? []).length === 0 ? ListEmptyComponent : (data as any[]).map((item, index) => React.createElement(React.Fragment, { key: keyExtractor(item) }, renderItem({ item, index })))),
  TouchableOpacity: ({ children, onPress, disabled, accessibilityRole, accessibilityLabel }: any) =>
    React.createElement("button", { onClick: onPress, disabled, role: accessibilityRole, "aria-label": accessibilityLabel }, children),
  Pressable: ({ children, onPress, disabled, accessibilityRole, accessibilityLabel }: any) =>
    React.createElement("button", { onClick: (e: any) => { e.stopPropagation(); onPress?.(e); }, disabled, role: accessibilityRole, "aria-label": accessibilityLabel }, children),
  Alert: { alert: (title: string, message: string, buttons: any[]) => { alerts.last = { title, message, buttons }; } },
  StyleSheet: { create: (s: any) => s, hairlineWidth: 1 },
}));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: () => null }));
const router = vi.hoisted(() => ({ push: vi.fn(), back: vi.fn() }));
vi.mock("expo-router", () => ({
  Stack: { Screen: ({ options }: any) => React.createElement("div", null, options.headerRight?.()) },
  useLocalSearchParams: () => ({ id: "pl-1" }),
  useRouter: () => router,
}));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string, o?: Record<string, unknown>) => (o?.name ? `${k}:${o.name}` : k) }),
}));
vi.mock("../../../src/providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { bg: "#000", surface: "#111", text: "#fff", textMuted: "#888", accent: "#f00", border: "#333", danger: "#f33" }, radii: { md: 8, sm: 4 } }),
}));
vi.mock("../../../src/components/LoadFailed", () => ({ LoadFailed: ({ onRetry }: any) => React.createElement("button", { onClick: onRetry }, "retry") }));
vi.mock("../../../src/components/SmartRulesEditor", () => ({
  SmartRulesEditor: ({ visible, onSave }: any) => (visible ? React.createElement("button", { onClick: () => onSave([{ field: "genre", operator: "eq", value: "Drama" }]) }, "save-rules") : null),
}));
const api = vi.hoisted(() => ({
  detail: { data: undefined as unknown, isLoading: false, isError: false, refetch: vi.fn() },
  del: vi.fn(), remove: vi.fn(), reorder: vi.fn(), update: vi.fn(),
}));
vi.mock("../../../src/api/playlists", () => ({
  usePlaylistDetail: () => api.detail,
  useDeletePlaylist: () => ({ mutateAsync: api.del }),
  useRemoveFromPlaylist: () => ({ mutate: api.remove }),
  useReorderPlaylistItems: () => ({ mutate: api.reorder }),
  useUpdatePlaylist: () => ({ mutate: api.update }),
}));

const setQueue = vi.hoisted(() => vi.fn());
vi.mock("../../../src/stores/musicQueue", () => ({
  useMusicQueueStore: (sel: (s: { setQueue: typeof setQueue }) => unknown) => sel({ setQueue }),
  trackToQueueTrack: (t: { id?: string; title?: string; artist?: string }) => ({ id: t.id ?? "", title: t.title ?? "", artist: t.artist ?? "" }),
}));

import { toast, useDemoStore } from "@evey/store";
import PlaylistDetailScreen from "./[id]";

const manual = { id: "pl-1", name: "Mix", type: "manual", items: [{ media_item_id: "m1", title: "One" }, { media_item_id: "m2", title: "Two" }, { media_item_id: "m3", title: "Three" }] };

beforeEach(() => {
  vi.clearAllMocks();
  alerts.last = null;
  gate.needsPin = false;
  getItem.mockImplementation(async (id: string) => ({ id, type: "MEDIA_ITEM_TYPE_MOVIE", officialRating: "R" }));
  api.detail = { data: manual, isLoading: false, isError: false, refetch: vi.fn() };
  api.del.mockResolvedValue({});
  useDemoStore.getState().setDemoMode(false);
});

describe("playlist detail screen (mobile)", () => {
  it("reorders by swapping and renumbering every row, removes after confirmation, opens a title", () => {
    render(<PlaylistDetailScreen />);
    const ups = screen.getAllByRole("button", { name: "media.playlist.moveItemUp" }) as HTMLButtonElement[];
    const downs = screen.getAllByRole("button", { name: "media.playlist.moveItemDown" }) as HTMLButtonElement[];
    expect(ups[0].disabled).toBe(true);
    expect(downs[2].disabled).toBe(true);
    fireEvent.click(downs[0]);
    expect(api.reorder).toHaveBeenCalledWith({
      playlistId: "pl-1",
      items: [{ mediaItemId: "m2", sortOrder: 0 }, { mediaItemId: "m1", sortOrder: 1 }, { mediaItemId: "m3", sortOrder: 2 }],
    }, expect.objectContaining({ onError: expect.any(Function) }));

    fireEvent.click(screen.getAllByRole("button", { name: "media.playlist.removeItem" })[2]);
    expect(api.remove).not.toHaveBeenCalled();
    alerts.last.buttons.find((b: any) => b.style === "destructive").onPress();
    expect(api.remove).toHaveBeenCalledWith({ playlistId: "pl-1", mediaItemId: "m3" }, expect.objectContaining({ onError: expect.any(Function) }));

    fireEvent.click(screen.getByRole("button", { name: "Two" }));
    expect(router.push).toHaveBeenCalledWith("/media/m2");
  });

  it("deletes the playlist after a confirmation by name and goes back; a refused delete is told", async () => {
    render(<PlaylistDetailScreen />);
    fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
    expect(alerts.last.message).toBe("media.playlist.confirmDelete:Mix");
    await alerts.last.buttons.find((b: any) => b.style === "destructive").onPress();
    expect(api.del).toHaveBeenCalledWith("pl-1");
    expect(router.back).toHaveBeenCalledTimes(1);

    api.del.mockRejectedValueOnce(new Error("403"));
    fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
    await alerts.last.buttons.find((b: any) => b.style === "destructive").onPress();
    await waitFor(() => expect(alerts.last.title).toBe("common.error"));
    expect(router.back).toHaveBeenCalledTimes(1);
  });

  // The phone downloads a playlist title by title (a ZIP is not playable offline).
  it("downloads every title of the playlist from the header", () => {
    render(<PlaylistDetailScreen />);
    fireEvent.click(screen.getByRole("button", { name: "media.playlist.download" }));
    expect(dl.downloadAll).toHaveBeenCalledTimes(1);
    expect(dl.ids).toEqual(["m1", "m2", "m3"]);
  });

  it("a smart playlist has no reorder or remove, only its rules editor", () => {
    api.detail.data = { ...manual, type: "smart", rules: [{ field: "year", operator: "gte", value: "2000" }] };
    render(<PlaylistDetailScreen />);
    expect(screen.queryByRole("button", { name: "media.playlist.moveItemUp" })).toBeNull();
    expect(screen.queryByRole("button", { name: "media.playlist.removeItem" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "media.playlist.editRules" }));
    fireEvent.click(screen.getByText("save-rules"));
    expect(api.update).toHaveBeenCalledWith({ id: "pl-1", rules: [{ field: "genre", operator: "eq", value: "Drama" }] }, expect.objectContaining({ onError: expect.any(Function) }));
  });

  // The demo's playlists are the shared account's and the server refuses
  // them: reorder, remove, delete and the rules are greyed, a press reaches
  // nothing; opening a title and the download stay.
  it("greys every playlist edit on the demo", () => {
    useDemoStore.getState().setDemoMode(true);
    const { unmount } = render(<PlaylistDetailScreen />);
    const locked = [
      ...screen.getAllByRole("button", { name: "media.playlist.moveItemUp" }),
      ...screen.getAllByRole("button", { name: "media.playlist.moveItemDown" }),
      ...screen.getAllByRole("button", { name: "media.playlist.removeItem" }),
      screen.getByRole("button", { name: "common.delete" }),
    ] as HTMLButtonElement[];
    for (const b of locked) {
      expect(b.disabled).toBe(true);
      fireEvent.click(b);
    }
    expect(alerts.last).toBeNull();
    expect(api.reorder).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Two" }));
    expect(router.push).toHaveBeenCalledWith("/media/m2");
    fireEvent.click(screen.getByRole("button", { name: "media.playlist.download" }));
    expect(dl.downloadAll).toHaveBeenCalledTimes(1);
    unmount();

    api.detail.data = { ...manual, type: "smart", rules: [] };
    render(<PlaylistDetailScreen />);
    const rules = screen.getByRole("button", { name: "media.playlist.editRules" }) as HTMLButtonElement;
    expect(rules.disabled).toBe(true);
    fireEvent.click(rules);
    expect(screen.queryByText("save-rules")).toBeNull();
  });

  it("keeps failure, absence and loading apart", () => {
    api.detail = { data: undefined, isLoading: false, isError: true, refetch: vi.fn() };
    const first = render(<PlaylistDetailScreen />);
    expect(screen.queryByText("media.playlist.notFound")).toBeNull();
    fireEvent.click(screen.getByText("retry"));
    expect(api.detail.refetch).toHaveBeenCalledTimes(1);
    first.unmount();

    api.detail = { data: undefined, isLoading: false, isError: false, refetch: vi.fn() };
    const second = render(<PlaylistDetailScreen />);
    expect(screen.getByText("media.playlist.notFound")).toBeTruthy();
    second.unmount();

    api.detail = { data: undefined, isLoading: true, isError: false, refetch: vi.fn() };
    render(<PlaylistDetailScreen />);
    expect(screen.getByTestId("spinner")).toBeTruthy();
  });

  it("plays the videos from the first one, or from the row asked for", async () => {
    render(<PlaylistDetailScreen />);
    fireEvent.click(screen.getByRole("button", { name: "common.playAll" }));
    await waitFor(() => expect(router.push).toHaveBeenCalledWith("/(auth)/player/m1?playlist=pl-1&entry=m1"));
    fireEvent.click(screen.getByRole("button", { name: "media.playlist.playFrom: Two" }));
    await waitFor(() => expect(router.push).toHaveBeenCalledWith("/(auth)/player/m2?playlist=pl-1&entry=m2"));
  });

  // The title's own page, where the PIN is asked, is not on the way.
  it("asks for the parental PIN before it plays", async () => {
    gate.needsPin = true;
    render(<PlaylistDetailScreen />);
    fireEvent.click(screen.getByRole("button", { name: "common.playAll" }));
    fireEvent.click(await screen.findByText("verify-pin"));
    expect(router.push).toHaveBeenCalledTimes(1);
    expect(router.push).toHaveBeenCalledWith("/(auth)/player/m1?playlist=pl-1&entry=m1");
  });

  it("says so when nothing in the playlist can be played any more", async () => {
    getItem.mockRejectedValue(Object.assign(new Error("gone"), { httpStatus: 404 }));
    const info = vi.spyOn(toast, "info");
    render(<PlaylistDetailScreen />);
    fireEvent.click(screen.getByRole("button", { name: "common.playAll" }));
    await waitFor(() => expect(info).toHaveBeenCalledWith("common.playAllEmpty"));
    expect(router.push).not.toHaveBeenCalled();
  });

  // A track of a mixed playlist opened the video page under its own id, which
  // answers 404: it plays in the music player with the playlist's other
  // tracks, from the pressed one on, and its row names the artist.
  it("plays a music track in the music player and names its artist", () => {
    api.detail = {
      data: {
        id: "pl-1", name: "Mixed", type: "manual",
        items: [
          { media_item_id: "t-1", media_type: "music", title: "First song", artist: "An artist" },
          { media_item_id: "m-1", media_type: "video", title: "A film" },
          { media_item_id: "t-2", media_type: "music", title: "Second song", artist: "Another artist" },
        ],
      },
      isLoading: false, isError: false, refetch: vi.fn(),
    };
    render(<PlaylistDetailScreen />);

    expect(screen.getByText("An artist")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Second song" }));
    expect(setQueue).toHaveBeenCalledWith(
      [
        { id: "t-1", title: "First song", artist: "An artist" },
        { id: "t-2", title: "Second song", artist: "Another artist" },
      ],
      1,
    );
    expect(router.push).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "A film" }));
    expect(router.push).toHaveBeenCalledWith("/media/m-1");
  });
});
