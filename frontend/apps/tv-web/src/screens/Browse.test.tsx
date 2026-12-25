import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";

const navigateMock = vi.fn();
const markUnwatched = vi.fn();
const markRead = vi.fn();
const markAllRead = vi.fn();
const notifications = vi.fn();
const infiniteQuery = vi.fn();
const playlistDetail = vi.fn(() => ({ data: undefined as unknown, isLoading: false, isError: false, refetch: vi.fn() }));
const setQueue = vi.fn();

vi.mock("../tv/focus", () => ({
  useArrivalFocus: () => {},
  FocusRoot: ({ children, className }: any) => <div className={className}>{children}</div>,
  useFocusable: () => ({ ref: { current: null }, focused: false, focusSelf: () => {} }),
}));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("../app/router", () => ({ navigate: (...a: unknown[]) => navigateMock(...a), goBack: vi.fn() }));
const authState = { profileId: "prf-1", accessToken: "t" };
const demoState = { demoMode: false };
vi.mock("@evey/store", () => ({
  useAuthStore: Object.assign((sel: any) => sel(authState), { getState: () => authState }),
  useDemoStore: (sel: any) => sel(demoState),
  toast: { error: vi.fn(), success: vi.fn(), info: vi.fn() },
}));
vi.mock("@tanstack/react-query", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-query")>()),
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
  useQueries: () => [],
  useQuery: () => ({ data: undefined }),
  useInfiniteQuery: () => infiniteQuery(),
}));
const getItem = vi.fn();
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  libraryServiceGetMediaItem: (id: string) => getItem(id),
  useLibraryServiceListLibraries: () => ({ data: { libraries: [] }, isLoading: false }),
  useLibraryServiceSearchMedia: () => ({ data: { items: [] }, isLoading: false }),
  useLibraryServiceListMediaItems: () => ({ data: { items: [] }, isLoading: false }),
  usePlaybackServiceMarkAsUnwatched: () => ({ mutate: markUnwatched, isPending: false }),
  useNotificationServiceListNotifications: () => notifications(),
  useNotificationServiceMarkRead: () => ({ mutate: markRead }),
  useNotificationServiceMarkAllRead: () => ({ mutate: markAllRead }),
  playbackServiceGetWatchHistory: vi.fn(),
  getPlaybackServiceGetWatchHistoryQueryKey: () => ["history"],
  getNotificationServiceListNotificationsQueryKey: () => ["notifications"],
  getNotificationServiceGetUnreadCountQueryKey: () => ["unread"],
}));
vi.mock("@evey/client", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/client")>()),
  useCollections: () => ({ data: { collections: [] }, isLoading: false }),
  useCollection: () => ({ data: undefined, isLoading: false }),
  useFavoritesList: () => ({ data: [], isLoading: false }),
  usePlaylistList: () => ({ data: [], isLoading: false }),
  usePlaylistDetail: () => playlistDetail(),
}));
vi.mock("../music/queue", () => ({
  useMusicQueueStore: (sel: (s: { setQueue: typeof setQueue }) => unknown) => sel({ setQueue }),
  trackToQueueTrack: (t: { id?: string; title?: string; artist?: string }) => ({ id: t.id ?? "", title: t.title ?? "", artist: t.artist ?? "" }),
}));

import { HistoryScreen, NotificationsScreen, PlaylistScreen } from "./Browse";

beforeEach(() => {
  navigateMock.mockReset();
  markUnwatched.mockReset().mockResolvedValue({});
  markRead.mockReset();
  markAllRead.mockReset();
  infiniteQuery.mockReturnValue({
    data: { pages: [{ items: [{ mediaItemId: "m-1", title: "Watched film", percentComplete: 42, positionMs: "60000", durationMs: "600000", lastPlayedAt: new Date(0).toISOString(), mediaType: "movie" }] }] },
    isLoading: false,
    fetchNextPage: vi.fn(),
    hasNextPage: false,
    isFetchingNextPage: false,
  });
  notifications.mockReturnValue({
    data: { notifications: [{ id: "n-1", type: "media_added", mediaItemId: "m-9", createdAt: new Date(0).toISOString() }] },
    isLoading: false,
  });
});

describe("the watch history", () => {
  // A remote has no swipe: Remove is its own stop beside the row.
  it("names the title and offers to remove it", async () => {
    render(<HistoryScreen />);
    expect(screen.getByText("Watched film")).toBeTruthy();
    fireEvent.click(screen.getByText("common.remove"));
    expect(markUnwatched).toHaveBeenCalledWith({ mediaItemId: "m-1" });
  });

  it("opens the title it names", () => {
    render(<HistoryScreen />);
    fireEvent.click(screen.getByText("Watched film"));
    expect(navigateMock).toHaveBeenCalledWith({ name: "media", mediaId: "m-1" });
  });
});

describe("the notifications", () => {
  it("marks one read and opens what it is about", () => {
    render(<NotificationsScreen />);
    // The row, not the heading or the mark-all button.
    fireEvent.click(document.querySelectorAll(".notif-row")[0]);
    expect(markRead).toHaveBeenCalledWith({ id: "n-1" });
    expect(navigateMock).toHaveBeenCalledWith({ name: "media", mediaId: "m-9" });
  });

  it("offers mark-all-read only while something is unread", () => {
    render(<NotificationsScreen />);
    expect(screen.getByText("common.notifications.markAllRead")).toBeTruthy();
    notifications.mockReturnValue({ data: { notifications: [{ id: "n-1", readAt: new Date(0).toISOString() }] }, isLoading: false });
    render(<NotificationsScreen />);
    expect(screen.getAllByText("common.notifications.markAllRead")).toHaveLength(1);
  });

  // The unread list is the shared account's on the demo and the server refuses
  // the read marks: no mark-all offered, and opening one marks nothing.
  it("marks nothing on the demo", () => {
    demoState.demoMode = true;
    try {
      render(<NotificationsScreen />);
      expect(screen.queryByText("common.notifications.markAllRead")).toBeNull();
    } finally {
      demoState.demoMode = false;
    }
  });
});

describe("a playlist's videos", () => {
  it("play from the first one, or from the row asked for", async () => {
    getItem.mockImplementation(async (id: string) => ({ id, type: "MEDIA_ITEM_TYPE_MOVIE" }));
    playlistDetail.mockReturnValue({
      data: { id: "pl-1", name: "Films", items: [{ media_item_id: "m-1", title: "One" }, { media_item_id: "m-2", title: "Two" }] },
      isLoading: false, isError: false, refetch: vi.fn(),
    });
    render(<PlaylistScreen playlistId="pl-1" />);
    fireEvent.click(screen.getByText("common.playAll"));
    await waitFor(() => expect(navigateMock).toHaveBeenCalledWith({ name: "player", mediaId: "m-1", playlist: { playlistId: "pl-1", entryId: "m-1" } }));
    const rowButtons = document.querySelectorAll(".playlist-play");
    fireEvent.click(rowButtons[1]);
    await waitFor(() => expect(navigateMock).toHaveBeenCalledWith({ name: "player", mediaId: "m-2", playlist: { playlistId: "pl-1", entryId: "m-2" } }));
  });
});

// A track of a mixed playlist opened the video page under its own id, which
// answers 404: it plays in the music player with the playlist's other tracks,
// from the pressed one on, and its row names the artist.
describe("a playlist's music tracks", () => {
  it("play in the music player instead of opening the video page", () => {
    playlistDetail.mockReturnValue({
      data: {
        id: "pl-1", name: "Mixed",
        items: [
          { media_item_id: "t-1", media_type: "music", title: "First song", artist: "An artist" },
          { media_item_id: "m-1", media_type: "video", title: "A film" },
          { media_item_id: "t-2", media_type: "music", title: "Second song", artist: "Another artist" },
        ],
      },
      isLoading: false, isError: false, refetch: vi.fn(),
    });
    setQueue.mockReset();
    render(<PlaylistScreen playlistId="pl-1" />);

    expect(screen.getByText("An artist")).toBeTruthy();
    fireEvent.click(screen.getByText("Second song"));
    expect(setQueue).toHaveBeenCalledWith(
      [
        { id: "t-1", title: "First song", artist: "An artist" },
        { id: "t-2", title: "Second song", artist: "Another artist" },
      ],
      1,
    );
    expect(navigateMock).not.toHaveBeenCalled();

    fireEvent.click(screen.getByText("A film"));
    expect(navigateMock).toHaveBeenCalledWith({ name: "media", mediaId: "m-1" });
  });
});
