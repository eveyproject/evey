import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, act, waitFor } from "@testing-library/react";
import React from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const listMediaItemsMock = vi.fn().mockReturnValue({ data: undefined });
const playlistItemsMock = vi.fn();
const getItemMock = vi.fn();
const listChildrenMock = vi.fn();
vi.mock("@evey/api", () => ({
  eveyFetch: vi.fn(),
  playlistServiceGetPlaylistItems: (...args: unknown[]) => playlistItemsMock(...args),
  libraryServiceGetMediaItem: (id: string) => getItemMock(id),
  libraryServiceListMediaItems: (params: { parentId?: string }) => listChildrenMock(params),
  useLibraryServiceListMediaItems: (...args: unknown[]) => listMediaItemsMock(...args),
}));

import { useNextEpisode } from "./useNextEpisode";
import type { V1MediaItem } from "@evey/api";

function createWrapper() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: React.ReactNode }) =>
    React.createElement(QueryClientProvider, { client: qc }, children);
}

function makeEpisode(id: string, index: number, parentId = "season-1"): V1MediaItem {
  return { id, type: "MEDIA_ITEM_TYPE_EPISODE", parentId, indexNumber: index } as V1MediaItem;
}

const ep1 = makeEpisode("ep1", 1);
const ep2 = makeEpisode("ep2", 2);
const ep3 = makeEpisode("ep3", 3);

beforeEach(() => {
  vi.useFakeTimers();
  listMediaItemsMock.mockReset();
  listMediaItemsMock.mockReturnValue({ data: { items: [ep1, ep2, ep3] } });
});
afterEach(() => { vi.useRealTimers(); });

describe("useNextEpisode across seasons", () => {
  const season = (id: string, index: number) => ({ id, type: "MEDIA_ITEM_TYPE_SEASON", parentId: "show", indexNumber: index }) as V1MediaItem;
  const s1e9 = makeEpisode("s1e9", 9, "s1");
  const s2e1 = makeEpisode("s2e1", 1, "s2");
  const s2e2 = makeEpisode("s2e2", 2, "s2");
  const s3e1 = makeEpisode("s3e1", 1, "s3");

  beforeEach(() => {
    vi.useRealTimers();
    getItemMock.mockReset();
    listChildrenMock.mockReset();
    getItemMock.mockImplementation((id: string) => Promise.resolve(season(id, Number(id.slice(1)))));
    listChildrenMock.mockImplementation(({ parentId }: { parentId?: string }) => Promise.resolve({
      items: parentId === "show" ? [season("s3", 3), season("s1", 1), season("s2", 2)]
        : parentId === "s1" ? [s1e9]
        : parentId === "s3" ? [s3e1]
        : [],
    }));
    listMediaItemsMock.mockReturnValue({ data: { items: [s2e2, s2e1] } });
  });

  it("the last episode of a season leads to the first of the next season", async () => {
    const { result } = renderHook(
      () => useNextEpisode({ media: s2e2, currentTime: 0, duration: 100, onNavigate: vi.fn() }),
      { wrapper: createWrapper() },
    );
    await waitFor(() => expect(result.current.nextEpisode?.id).toBe("s3e1"));
    expect(result.current.previousEpisode?.id).toBe("s2e1");
  });

  it("the first episode of a season leads back to the last of the season before", async () => {
    const { result } = renderHook(
      () => useNextEpisode({ media: s2e1, currentTime: 0, duration: 100, onNavigate: vi.fn() }),
      { wrapper: createWrapper() },
    );
    await waitFor(() => expect(result.current.previousEpisode?.id).toBe("s1e9"));
    expect(result.current.nextEpisode?.id).toBe("s2e2");
  });

  it("the other seasons are not asked for in the middle of a season", () => {
    listMediaItemsMock.mockReturnValue({ data: { items: [ep1, ep2, ep3] } });
    renderHook(
      () => useNextEpisode({ media: ep2, currentTime: 0, duration: 100, onNavigate: vi.fn() }),
      { wrapper: createWrapper() },
    );
    expect(getItemMock).not.toHaveBeenCalled();
  });
});

describe("useNextEpisode", () => {
  it("finds next episode from siblings", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep1, currentTime: 0, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    expect(result.current.nextEpisode?.id).toBe("ep2");
  });

  it("returns null nextEpisode for last episode", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep3, currentTime: 0, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    expect(result.current.nextEpisode).toBeNull();
  });

  it("visible when in credits zone", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep1, currentTime: 75, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    expect(result.current.visible).toBe(true);
  });

  it("not visible when far from end", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep1, currentTime: 10, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    expect(result.current.visible).toBe(false);
  });

  it("detects video ended state", () => {
    const onNavigate = vi.fn();
    const { result, rerender } = renderHook(
      ({ currentTime }) => useNextEpisode({ media: ep1, currentTime, duration: 100, onNavigate }),
      { initialProps: { currentTime: 50 }, wrapper: createWrapper() },
    );

    expect(result.current.ended).toBe(false);

    rerender({ currentTime: 99.8 });
    expect(result.current.ended).toBe(true);
    expect(result.current.visible).toBe(true);
  });

  it("cancel stops auto-navigation", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep1, currentTime: 99.8, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    act(() => { result.current.cancel(); });
    act(() => { vi.advanceTimersByTime(10000); });

    expect(onNavigate).not.toHaveBeenCalled();
    expect(result.current.visible).toBe(false);
  });

  it("playNow navigates immediately", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep1, currentTime: 75, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    act(() => { result.current.playNow(); });
    expect(onNavigate).toHaveBeenCalledWith("ep2");
  });

  it("finds previous episode from siblings", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep2, currentTime: 0, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    expect(result.current.previousEpisode?.id).toBe("ep1");
  });

  it("returns null previousEpisode for the first episode", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep1, currentTime: 0, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    expect(result.current.previousEpisode).toBeNull();
  });

  it("playPrevious navigates to the previous episode", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep2, currentTime: 0, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    act(() => { result.current.playPrevious(); });
    expect(onNavigate).toHaveBeenCalledWith("ep1");
  });

  it("playPrevious is a no-op on the first episode", () => {
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: ep1, currentTime: 0, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    act(() => { result.current.playPrevious(); });
    expect(onNavigate).not.toHaveBeenCalled();
  });

  // Item 2: the per-profile "auto-play next episode" preference. Off means
  // the card stays put instead of counting down into another episode on its
  // own - only an explicit playNow/playPrevious may navigate.
  describe("autoAdvance: false", () => {
    it("never navigates on its own, even long after the video ended", () => {
      const onNavigate = vi.fn();
      const { result, rerender } = renderHook(
        ({ currentTime }) =>
          useNextEpisode({ media: ep1, currentTime, duration: 100, onNavigate, autoAdvance: false }),
        { initialProps: { currentTime: 50 }, wrapper: createWrapper() },
      );

      rerender({ currentTime: 99.8 });
      act(() => { vi.advanceTimersByTime(6000); });

      expect(onNavigate).not.toHaveBeenCalled();
      expect(result.current.visible).toBe(true);
    });

    it("playNow still navigates", () => {
      const onNavigate = vi.fn();
      const { result } = renderHook(
        () => useNextEpisode({ media: ep1, currentTime: 75, duration: 100, onNavigate, autoAdvance: false }),
        { wrapper: createWrapper() },
      );

      act(() => { result.current.playNow(); });
      expect(onNavigate).toHaveBeenCalledWith("ep2");
    });
  });

  it("not visible for non-episode media", () => {
    listMediaItemsMock.mockReturnValue({ data: undefined });
    const movie = { id: "m1", type: "MEDIA_ITEM_TYPE_MOVIE" } as V1MediaItem;
    const onNavigate = vi.fn();
    const { result } = renderHook(
      () => useNextEpisode({ media: movie, currentTime: 99, duration: 100, onNavigate }),
      { wrapper: createWrapper() },
    );

    expect(result.current.nextEpisode).toBeNull();
    expect(result.current.visible).toBe(false);
  });
});

// Started from a playlist, a film has a next title too, and an episode's next
// is the playlist's, not its season's.
describe("useNextEpisode - in a playlist", () => {
  const film = (id: string) => ({ id, type: "MEDIA_ITEM_TYPE_MOVIE" }) as V1MediaItem;
  const inPlaylist = (media: V1MediaItem, entryId: string, onNavigate = vi.fn()) =>
    renderHook(
      () => useNextEpisode({ media, currentTime: 75, duration: 100, onNavigate, playlist: { playlistId: "pl", entryId } }),
      { wrapper: createWrapper() },
    );
  beforeEach(() => {
    vi.useRealTimers();
    playlistItemsMock.mockReset().mockResolvedValue({
      items: [{ mediaItemId: "f1" }, { mediaItemId: "song", mediaType: "music" }, { mediaItemId: "ep1", mediaType: "video" }, { mediaItemId: "f2" }],
    });
    getItemMock.mockReset().mockImplementation(async (id: string) => (id === "ep1" ? ep1 : film(id)));
  });

  it("offers the playlist's next video after a film, tracks left out", async () => {
    const onNavigate = vi.fn();
    const { result } = inPlaylist(film("f1"), "f1", onNavigate);
    await waitFor(() => expect(result.current.nextEpisode?.id).toBe("ep1"));
    expect(result.current.visible).toBe(true);
    act(() => { result.current.playNow(); });
    expect(onNavigate).toHaveBeenCalledWith("ep1");
    expect(result.current.playlistRefFor("ep1")).toEqual({ playlistId: "pl", entryId: "ep1" });
  });

  it("leaves an episode for the playlist's next title, not its season's", async () => {
    const { result } = inPlaylist(ep1, "ep1");
    await waitFor(() => expect(result.current.nextEpisode?.id).toBe("f2"));
    expect(result.current.previousEpisode?.id).toBe("f1");
    // One picked in the episode list keeps the entry playing.
    expect(result.current.playlistRefFor("ep3")).toEqual({ playlistId: "pl", entryId: "ep1" });
  });

  it("ends with the playlist", async () => {
    const { result } = inPlaylist(film("f2"), "f2");
    await waitFor(() => expect(result.current.previousEpisode?.id).toBe("ep1"));
    expect(result.current.nextEpisode).toBeNull();
  });
});

// What the web's own overlay already guarded, and the shared hook (the phone,
// both televisions) did not.
// An unnumbered episode arrives as indexNumber 0 with hasIndexNumber false:
// sorted as a number it sat before episode 1, which then offered it as
// "previous" and never reached it as "next". A real E00 stays first.
describe("useNextEpisode - an unnumbered episode", () => {
  const unnumbered = { ...makeEpisode("extra", 0), hasIndexNumber: false } as V1MediaItem;
  beforeEach(() => {
    listMediaItemsMock.mockReturnValue({ data: { items: [unnumbered, ep2, ep1] } });
  });

  it("comes after the numbered episodes, never ahead of episode 1", () => {
    const { result } = renderHook(
      () => useNextEpisode({ media: ep1, currentTime: 0, duration: 100, onNavigate: vi.fn() }),
      { wrapper: createWrapper() },
    );
    expect(result.current.previousEpisode).toBeNull();
    expect(result.current.nextEpisode?.id).toBe("ep2");
  });

  it("leaves a real E00 ahead of episode 1", () => {
    const e00 = { ...makeEpisode("ep0", 0), hasIndexNumber: true } as V1MediaItem;
    listMediaItemsMock.mockReturnValue({ data: { items: [unnumbered, ep1, e00] } });
    const { result } = renderHook(
      () => useNextEpisode({ media: ep1, currentTime: 0, duration: 100, onNavigate: vi.fn() }),
      { wrapper: createWrapper() },
    );
    expect(result.current.previousEpisode?.id).toBe("ep0");
    expect(result.current.nextEpisode?.id).toBe("extra");
  });

  it("is the next episode after the last numbered one", () => {
    const { result } = renderHook(
      () => useNextEpisode({ media: ep2, currentTime: 0, duration: 100, onNavigate: vi.fn() }),
      { wrapper: createWrapper() },
    );
    expect(result.current.nextEpisode?.id).toBe("extra");
  });
});

describe("useNextEpisode - the web's guards", () => {
  it("clears the end state when the viewer seeks back from the end", () => {
    const onNavigate = vi.fn();
    const { result, rerender } = renderHook(
      ({ t }: { t: number }) => useNextEpisode({ media: ep1, currentTime: t, duration: 100, onNavigate, autoAdvance: false }),
      { wrapper: createWrapper(), initialProps: { t: 100 } },
    );
    expect(result.current.ended).toBe(true);
    rerender({ t: 20 });
    expect(result.current.ended).toBe(false);
    expect(result.current.visible).toBe(false);
  });

  it("moves to the next episode once, even when the caller hands a new callback afterwards", () => {
    const first = vi.fn();
    const { rerender } = renderHook(
      ({ cb }: { cb: (id: string) => void }) => useNextEpisode({ media: ep1, currentTime: 100, duration: 100, onNavigate: cb }),
      { wrapper: createWrapper(), initialProps: { cb: first } },
    );
    act(() => { vi.advanceTimersByTime(6000); });
    expect(first).toHaveBeenCalledTimes(1);
    const second = vi.fn();
    rerender({ cb: second });
    act(() => { vi.advanceTimersByTime(1000); });
    expect(second).not.toHaveBeenCalled();
  });
});
