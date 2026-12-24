import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { CardContextMenu } from "./MediaCardContextMenu";

// ── Mutable mock state ────────────────────────────────────────────────────────

const mockMarkWatchedMutate = vi.fn();
const mockMarkUnwatchedMutate = vi.fn();
const mockToggleFavMutate = vi.fn();
const mockNavigate = vi.fn();
const mockInvalidateQueries = vi.fn().mockResolvedValue(undefined);

// Capture onSuccess/onError from mutation option bags
let watchedOnSuccess: (() => void) | undefined;
let watchedOnError: (() => void) | undefined;
let unwatchedOnSuccess: (() => void) | undefined;
let unwatchedOnError: (() => void) | undefined;

let mockIsFav = false;
let mockProfileId: string | null = "prof-1";
let mockIsAdmin = true;

// ── Module mocks ──────────────────────────────────────────────────────────────

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mockNavigate,
}));

vi.mock("@tanstack/react-query", async (importActual) => {
  const actual = await importActual<typeof import("@tanstack/react-query")>();
  return {
    ...actual,
    useQueryClient: () => ({ invalidateQueries: mockInvalidateQueries }),
  };
});

// The refresh itself (every query on screen, coalesced) is pinned by
// @evey/client's own tests: here, only that the menu hands the mark to it.
const mockInvalidateWatchedState = vi.fn();
vi.mock("@/lib/invalidateWatchedState", () => ({
  invalidateWatchedState: (...a: unknown[]) => mockInvalidateWatchedState(...a),
}));

const mockGetMediaItem = vi.fn();
const mockMarkAsWatched = vi.fn();
vi.mock("@evey/api", () => ({
  libraryServiceGetMediaItem: (...a: unknown[]) => mockGetMediaItem(...a),
  playbackServiceMarkAsWatched: (...a: unknown[]) => mockMarkAsWatched(...a),
  usePlaybackServiceMarkAsWatched: (opts: {
    mutation?: { onSuccess?: () => void; onError?: () => void };
  }) => {
    watchedOnSuccess = opts?.mutation?.onSuccess;
    watchedOnError = opts?.mutation?.onError;
    return { mutate: mockMarkWatchedMutate };
  },
  usePlaybackServiceMarkAsUnwatched: (opts: {
    mutation?: { onSuccess?: () => void; onError?: () => void };
  }) => {
    unwatchedOnSuccess = opts?.mutation?.onSuccess;
    unwatchedOnError = opts?.mutation?.onError;
    return { mutate: mockMarkUnwatchedMutate };
  },
}));

vi.mock("@evey/store", () => ({
  toast: { success: vi.fn(), error: vi.fn() },
  useAuthStore: (fn: (s: { profileId: string | null; isAdmin: boolean }) => unknown) =>
    fn({ profileId: mockProfileId, isAdmin: mockIsAdmin }),
}));

vi.mock("@/hooks/useFavorite", () => ({
  useIsFavorite: () => ({ data: mockIsFav }),
  useToggleFavorite: () => ({ mutate: mockToggleFavMutate }),
}));

// ── Helpers ───────────────────────────────────────────────────────────────────

function createWrapper() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return ({ children }: { children: React.ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
}

const DEFAULT_POSITION = { x: 100, y: 200 };

function renderMenu(props: {
  mediaId?: string;
  onClose?: () => void;
  onAddToPlaylist?: () => void;
  onAddToCollection?: () => void;
  position?: { x: number; y: number };
  episodeSeasonId?: string;
}) {
  const onClose = props.onClose ?? vi.fn();
  const onAddToPlaylist = props.onAddToPlaylist ?? vi.fn();
  const onAddToCollection = props.onAddToCollection ?? vi.fn();
  return render(
    <CardContextMenu
      mediaId={props.mediaId ?? "mi-movie-1"}
      onClose={onClose}
      position={props.position ?? DEFAULT_POSITION}
      onAddToPlaylist={onAddToPlaylist}
      onAddToCollection={onAddToCollection}
      episodeSeasonId={props.episodeSeasonId}
    />,
    { wrapper: createWrapper() },
  );
}

// ── Tests ─────────────────────────────────────────────────────────────────────

describe("CardContextMenu", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockIsFav = false;
    mockProfileId = "prof-1";
    mockIsAdmin = true;
    watchedOnSuccess = undefined;
    watchedOnError = undefined;
    unwatchedOnSuccess = undefined;
    unwatchedOnError = undefined;
  });

  // ── Rendering: all items present ─────────────────────────────────────────────

  it("renders the menu container with role=menu", () => {
    renderMenu({});
    expect(screen.getByRole("menu")).toBeInTheDocument();
  });

  it("renders the edit-metadata item", () => {
    renderMenu({});
    expect(screen.getByTestId("media-context-menu-edit-metadata")).toBeInTheDocument();
  });

  it("renders the add-to-playlist item", () => {
    renderMenu({});
    expect(screen.getByTestId("media-context-menu-add-to-playlist")).toBeInTheDocument();
  });

  it("renders the add-to-collection item", () => {
    renderMenu({});
    expect(screen.getByTestId("media-context-menu-add-to-collection")).toBeInTheDocument();
  });

  it("hides the two admin-only items from a viewer, keeping the rest", () => {
    mockIsAdmin = false;
    renderMenu({});
    expect(screen.queryByTestId("media-context-menu-edit-metadata")).not.toBeInTheDocument();
    expect(screen.queryByTestId("media-context-menu-add-to-collection")).not.toBeInTheDocument();
    expect(screen.getByTestId("media-context-menu-add-to-playlist")).toBeInTheDocument();
    expect(screen.getByTestId("media-context-menu-mark-watched")).toBeInTheDocument();
    expect(screen.getByTestId("media-context-menu-add-to-favorites")).toBeInTheDocument();
  });

  it("renders the mark-watched item", () => {
    renderMenu({});
    expect(screen.getByTestId("media-context-menu-mark-watched")).toBeInTheDocument();
  });

  it("renders the mark-unwatched item", () => {
    renderMenu({});
    expect(screen.getByTestId("media-context-menu-mark-unwatched")).toBeInTheDocument();
  });

  // ── Favorite toggle: conditional label ───────────────────────────────────────

  it("shows 'Add to Favorites' label when item is not favorited", () => {
    mockIsFav = false;
    renderMenu({});
    expect(screen.getByTestId("media-context-menu-add-to-favorites")).toBeInTheDocument();
    expect(screen.queryByTestId("media-context-menu-remove-from-favorites")).not.toBeInTheDocument();
  });

  it("shows 'Remove from Favorites' label when item is favorited", () => {
    mockIsFav = true;
    renderMenu({});
    expect(screen.getByTestId("media-context-menu-remove-from-favorites")).toBeInTheDocument();
    expect(screen.queryByTestId("media-context-menu-add-to-favorites")).not.toBeInTheDocument();
  });

  it("favorite item displays 'Add to Favorites' text when not favorited", () => {
    mockIsFav = false;
    renderMenu({});
    expect(screen.getByText("Add to Favorites")).toBeInTheDocument();
  });

  it("favorite item displays 'Remove from Favorites' text when favorited", () => {
    mockIsFav = true;
    renderMenu({});
    expect(screen.getByText("Remove from Favorites")).toBeInTheDocument();
  });

  // ── Favorite toggle: mutation payload ────────────────────────────────────────

  it("clicking favorite (not fav) calls toggleFav.mutate with false", () => {
    mockIsFav = false;
    renderMenu({});
    fireEvent.click(screen.getByTestId("media-context-menu-add-to-favorites"));
    expect(mockToggleFavMutate).toHaveBeenCalledOnce();
    expect(mockToggleFavMutate).toHaveBeenCalledWith(false);
  });

  it("clicking favorite (already fav) calls toggleFav.mutate with true", () => {
    mockIsFav = true;
    renderMenu({});
    fireEvent.click(screen.getByTestId("media-context-menu-remove-from-favorites"));
    expect(mockToggleFavMutate).toHaveBeenCalledOnce();
    expect(mockToggleFavMutate).toHaveBeenCalledWith(true);
  });

  it("clicking favorite calls onClose", () => {
    const onClose = vi.fn();
    mockIsFav = false;
    renderMenu({ onClose });
    fireEvent.click(screen.getByTestId("media-context-menu-add-to-favorites"));
    expect(onClose).toHaveBeenCalledOnce();
  });

  // ── Mark watched mutation payload ─────────────────────────────────────────────

  it("clicking mark-watched calls markWatched.mutate with mediaItemId and profileId", () => {
    renderMenu({ mediaId: "mi-ep-1" });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-watched"));
    expect(mockMarkWatchedMutate).toHaveBeenCalledOnce();
    expect(mockMarkWatchedMutate).toHaveBeenCalledWith({
      mediaItemId: "mi-ep-1",
      params: { profileId: "prof-1" },
    });
  });

  it("clicking mark-unwatched calls markUnwatched.mutate with mediaItemId and profileId", () => {
    renderMenu({ mediaId: "mi-ep-2" });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-unwatched"));
    expect(mockMarkUnwatchedMutate).toHaveBeenCalledOnce();
    expect(mockMarkUnwatchedMutate).toHaveBeenCalledWith({
      mediaItemId: "mi-ep-2",
      params: { profileId: "prof-1" },
    });
  });

  // ── Mark watched: no profile guard ───────────────────────────────────────────

  it("shows error toast and calls onClose when mark-watched clicked without profileId", async () => {
    const { toast } = await import("@evey/store");
    const onClose = vi.fn();
    mockProfileId = null;
    renderMenu({ onClose });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-watched"));
    expect(mockMarkWatchedMutate).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalled();
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("shows error toast and calls onClose when mark-unwatched clicked without profileId", async () => {
    const { toast } = await import("@evey/store");
    const onClose = vi.fn();
    mockProfileId = null;
    renderMenu({ onClose });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-unwatched"));
    expect(mockMarkUnwatchedMutate).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalled();
    expect(onClose).toHaveBeenCalledOnce();
  });

  // ── Mark watched: onSuccess / onError callbacks ───────────────────────────────

  it("markWatched onSuccess refreshes the watched state of the title", async () => {
    renderMenu({ mediaId: "mi-test" });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-watched"));
    watchedOnSuccess?.();
    await waitFor(() => expect(mockInvalidateWatchedState).toHaveBeenCalledWith(expect.anything(), "mi-test"));
  });

  it("markWatched onSuccess shows success toast", async () => {
    const { toast } = await import("@evey/store");
    renderMenu({});
    fireEvent.click(screen.getByTestId("media-context-menu-mark-watched"));
    watchedOnSuccess?.();
    await waitFor(() => expect(toast.success).toHaveBeenCalled());
  });

  it("markWatched onSuccess calls onClose", async () => {
    const onClose = vi.fn();
    renderMenu({ onClose });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-watched"));
    watchedOnSuccess?.();
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it("markWatched onError shows error toast", async () => {
    const { toast } = await import("@evey/store");
    renderMenu({});
    fireEvent.click(screen.getByTestId("media-context-menu-mark-watched"));
    watchedOnError?.();
    await waitFor(() => expect(toast.error).toHaveBeenCalled());
  });

  it("markWatched onError calls onClose", async () => {
    const onClose = vi.fn();
    renderMenu({ onClose });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-watched"));
    watchedOnError?.();
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it("markUnwatched onSuccess refreshes the watched state of the title", async () => {
    renderMenu({ mediaId: "mi-test" });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-unwatched"));
    unwatchedOnSuccess?.();
    await waitFor(() => expect(mockInvalidateWatchedState).toHaveBeenCalledWith(expect.anything(), "mi-test"));
  });

  it("markUnwatched onSuccess shows success toast", async () => {
    const { toast } = await import("@evey/store");
    renderMenu({});
    fireEvent.click(screen.getByTestId("media-context-menu-mark-unwatched"));
    unwatchedOnSuccess?.();
    await waitFor(() => expect(toast.success).toHaveBeenCalled());
  });

  it("markUnwatched onError shows error toast", async () => {
    const { toast } = await import("@evey/store");
    renderMenu({});
    fireEvent.click(screen.getByTestId("media-context-menu-mark-unwatched"));
    unwatchedOnError?.();
    await waitFor(() => expect(toast.error).toHaveBeenCalled());
  });

  // ── Edit metadata: navigate + close ──────────────────────────────────────────

  it("clicking edit-metadata calls navigate to /media/$mediaId with edit:true", () => {
    renderMenu({ mediaId: "mi-movie-1" });
    fireEvent.click(screen.getByTestId("media-context-menu-edit-metadata"));
    expect(mockNavigate).toHaveBeenCalledOnce();
    expect(mockNavigate).toHaveBeenCalledWith(
      expect.objectContaining({
        to: "/media/$mediaId",
        params: { mediaId: "mi-movie-1" },
      }),
    );
  });

  it("clicking edit-metadata calls onClose", () => {
    const onClose = vi.fn();
    renderMenu({ onClose });
    fireEvent.click(screen.getByTestId("media-context-menu-edit-metadata"));
    expect(onClose).toHaveBeenCalledOnce();
  });

  // ── Add to playlist + collection callbacks ────────────────────────────────────

  it("clicking add-to-playlist calls onClose then onAddToPlaylist", () => {
    const onClose = vi.fn();
    const onAddToPlaylist = vi.fn();
    renderMenu({ onClose, onAddToPlaylist });
    fireEvent.click(screen.getByTestId("media-context-menu-add-to-playlist"));
    expect(onClose).toHaveBeenCalledOnce();
    expect(onAddToPlaylist).toHaveBeenCalledOnce();
  });

  it("clicking add-to-collection calls onClose then onAddToCollection", () => {
    const onClose = vi.fn();
    const onAddToCollection = vi.fn();
    renderMenu({ onClose, onAddToCollection });
    fireEvent.click(screen.getByTestId("media-context-menu-add-to-collection"));
    expect(onClose).toHaveBeenCalledOnce();
    expect(onAddToCollection).toHaveBeenCalledOnce();
  });

  // ── Outside click closes menu ─────────────────────────────────────────────────

  it("mousedown outside the menu calls onClose", () => {
    const onClose = vi.fn();
    renderMenu({ onClose });
    fireEvent.mouseDown(document.body);
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("mousedown inside the menu does NOT call onClose", () => {
    const onClose = vi.fn();
    renderMenu({ onClose });
    fireEvent.mouseDown(screen.getByRole("menu"));
    expect(onClose).not.toHaveBeenCalled();
  });

  // ── Keyboard: Escape closes menu ─────────────────────────────────────────────

  it("pressing Escape calls onClose", () => {
    const onClose = vi.fn();
    renderMenu({ onClose });
    fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
    expect(onClose).toHaveBeenCalledOnce();
  });

  // ── Position is applied via inline style ──────────────────────────────────────

  it("renders the menu at the provided position", () => {
    renderMenu({ position: { x: 350, y: 450 } });
    const menu = screen.getByRole("menu");
    expect(menu).toHaveStyle({ left: "350px", top: "450px" });
  });

  it("moves back inside the screen when opened near its bottom right corner", () => {
    const box = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({ width: 200, height: 300 } as DOMRect);
    renderMenu({ position: { x: window.innerWidth - 10, y: window.innerHeight - 10 } });
    expect(screen.getByRole("menu")).toHaveStyle({
      left: `${window.innerWidth - 208}px`,
      top: `${window.innerHeight - 308}px`,
    });
    box.mockRestore();
  });

  // ── Portal: the menu must escape the card's stacking context ─────────────────

  // Rendered inline, the menu sat inside the card's stacking context: a card
  // later in the DOM painted over it, so it opened UNDER the neighbouring
  // posters and was unclickable - and any transformed ancestor also broke its
  // `position: fixed`, dropping it hundreds of pixels from the cursor (user
  // report, 2026-09-04). Both symptoms come from where it is mounted, so that
  // is what this pins.
  it("mounts into document.body rather than inside the card tree", () => {
    const { container } = renderMenu({});
    const menu = screen.getByRole("menu");

    expect(container).not.toContainElement(menu);
    expect(menu.parentElement).toBe(document.body);
  });

  // ── Mark the whole series watched (an episode card) ──────────────────────────

  it("offers the series mark on an episode card only", () => {
    renderMenu({});
    expect(screen.queryByTestId("media-context-menu-mark-series-watched")).toBeNull();
  });

  it("marks the episode's series watched, through its season, and refreshes", async () => {
    const { toast } = await import("@evey/store");
    mockGetMediaItem.mockResolvedValue({ id: "season-1", parentId: "series-1" });
    mockMarkAsWatched.mockResolvedValue({});
    const onClose = vi.fn();
    renderMenu({ mediaId: "ep-3", episodeSeasonId: "season-1", onClose });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-series-watched"));
    expect(onClose).toHaveBeenCalled();
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith("Series marked as watched"));
    expect(mockGetMediaItem).toHaveBeenCalledWith("season-1");
    expect(mockMarkAsWatched).toHaveBeenCalledWith("series-1", { profileId: "prof-1" });
    expect(mockInvalidateWatchedState).toHaveBeenCalledWith(expect.anything(), "series-1");
    expect(mockMarkWatchedMutate).not.toHaveBeenCalled();
  });

  it("says so when the series cannot be marked", async () => {
    const { toast } = await import("@evey/store");
    mockGetMediaItem.mockResolvedValue({ id: "season-1" });
    renderMenu({ mediaId: "ep-3", episodeSeasonId: "season-1" });
    fireEvent.click(screen.getByTestId("media-context-menu-mark-series-watched"));
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("Could not mark the series as watched"));
    expect(mockMarkAsWatched).not.toHaveBeenCalled();
  });
});
