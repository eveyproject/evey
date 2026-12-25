import { beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ item: vi.fn(), list: vi.fn(), target: vi.fn() }));
vi.mock("@evey/api", () => ({
  libraryServiceGetMediaItem: (id: string) => api.item(id),
  libraryServiceListMediaItems: (p: { parentId: string }) => api.list(p.parentId),
  playbackServiceGetSeriesPlayTarget: (id: string) => api.target(id),
}));

import { findPlaylistNeighbours, findPlaylistStart, parsePlaylistRef, playlistRefQuery } from "./playlistPlayback";

const gone = () => Object.assign(new Error("not found"), { httpStatus: 404 });
const episode = (id: string, parentId: string, indexNumber: number, played = false) =>
  ({ id, parentId, indexNumber, type: "MEDIA_ITEM_TYPE_EPISODE", userData: { played } });
const season = (id: string, indexNumber: number) => ({ id, parentId: "show", indexNumber, type: "MEDIA_ITEM_TYPE_SEASON" });

const CHILDREN: Record<string, unknown[]> = {
  // Titles sort the server's answer, not the numbers.
  show: [season("s0", 0), season("s2", 2), season("s1", 1)],
  s0: [episode("special", "s0", 1)],
  s1: [episode("s1e2", "s1", 2), episode("s1e1", "s1", 1)],
  s2: [episode("s2e1", "s2", 1)],
  empty: [],
};
const ITEMS: Record<string, unknown> = {
  film: { id: "film", type: "MEDIA_ITEM_TYPE_MOVIE" },
  film2: { id: "film2", type: "MEDIA_ITEM_TYPE_MOVIE" },
  show: { id: "show", type: "MEDIA_ITEM_TYPE_SERIES" },
  empty: { id: "empty", type: "MEDIA_ITEM_TYPE_SERIES" },
  s1: season("s1", 1),
  ...Object.fromEntries([...CHILDREN.s0, ...CHILDREN.s1, ...CHILDREN.s2].map((e) => [(e as { id: string }).id, e])),
};

beforeEach(() => {
  api.item.mockReset().mockImplementation(async (id: string) => { if (!ITEMS[id]) throw gone(); return ITEMS[id]; });
  api.list.mockReset().mockImplementation(async (id: string) => ({ items: CHILDREN[id] ?? [] }));
  api.target.mockReset().mockRejectedValue(gone());
});

const around = async (entries: string[], entryId: string, mediaId: string) => {
  const { previous, next } = await findPlaylistNeighbours(entries, entryId, mediaId, "p1");
  const place = (p: typeof next) => (p ? `${p.entryId}/${p.item.id}` : null);
  return [place(previous), place(next)];
};

describe("the titles around the one playing", () => {
  it("follows the playlist's order between films", async () => {
    expect(await around(["film", "film2"], "film", "film")).toEqual([null, "film2/film2"]);
    expect(await around(["film", "film2"], "film2", "film2")).toEqual(["film/film", null]);
  });

  it("goes through a series in order, specials last, then on to the next entry", async () => {
    const list = ["film", "show", "film2"];
    const played: string[] = [];
    let place = { entryId: "film", mediaId: "film" };
    for (;;) {
      played.push(place.mediaId);
      const { next } = await findPlaylistNeighbours(list, place.entryId, place.mediaId, "p1");
      if (!next) break;
      place = { entryId: next.entryId, mediaId: next.item.id };
    }
    expect(played).toEqual(["film", "s1e1", "s1e2", "s2e1", "special", "film2"]);
  });

  it("walks back the same way", async () => {
    expect(await around(["film", "show", "film2"], "film2", "film2")).toEqual(["show/special", null]);
    expect(await around(["film", "show", "film2"], "show", "s2e1")).toEqual(["show/s1e2", "show/special"]);
    expect(await around(["film", "show"], "show", "s1e1")).toEqual(["film/film", "show/s1e2"]);
  });

  it("stays inside a season that was added on its own", async () => {
    expect(await around(["s1", "film"], "s1", "s1e2")).toEqual(["s1/s1e1", "film/film"]);
  });

  // The episode alone and its series are two entries: found by the title only,
  // the series would restart at the lone episode and never end.
  it("tells an episode added on its own from the same one inside its series", async () => {
    const list = ["s1e2", "show"];
    expect(await around(list, "s1e2", "s1e2")).toEqual([null, "show/s1e1"]);
    expect(await around(list, "show", "s1e2")).toEqual(["show/s1e1", "show/s2e1"]);
  });

  it("skips what was deleted, hidden or has no episode", async () => {
    expect(await around(["film", "deleted", "empty", "film2"], "film", "film")).toEqual([null, "film2/film2"]);
  });

  it("stops when the entry left the playlist", async () => {
    expect(await around(["film2"], "film", "film")).toEqual([null, null]);
  });

  it("reports a network failure instead of ending the playlist", async () => {
    api.item.mockRejectedValue(new Error("offline"));
    await expect(findPlaylistNeighbours(["film", "film2"], "film", "film", "p1")).rejects.toThrow("offline");
  });
});

describe("where the playlist starts", () => {
  it("opens a series where the profile is in it", async () => {
    api.target.mockResolvedValue({ item: ITEMS.s2e1, started: true });
    expect(await findPlaylistStart(["show"], undefined, "p1")).toMatchObject({ entryId: "show", item: { id: "s2e1" } });
  });

  it("opens a series on its first episode when the server does not say", async () => {
    expect((await findPlaylistStart(["show"], undefined, "p1"))?.item.id).toBe("s1e1");
  });

  it("opens a season on its first unwatched episode, or from the top once all are watched", async () => {
    api.list.mockResolvedValue({ items: [episode("a", "s1", 1, true), episode("b", "s1", 2)] });
    expect((await findPlaylistStart(["s1"], undefined, "p1"))?.item.id).toBe("b");
    api.list.mockResolvedValue({ items: [episode("a", "s1", 1, true), episode("b", "s1", 2, true)] });
    expect((await findPlaylistStart(["s1"], undefined, "p1"))?.item.id).toBe("a");
  });

  it("starts at the entry asked for, at the first playable one otherwise", async () => {
    expect((await findPlaylistStart(["film", "film2"], "film2", "p1"))?.item.id).toBe("film2");
    expect((await findPlaylistStart(["deleted", "film2"], undefined, "p1"))?.item.id).toBe("film2");
    expect(await findPlaylistStart(["deleted"], undefined, "p1")).toBeNull();
  });
});

describe("the playlist in the player's route", () => {
  it("round-trips, and is absent when half of it is missing", () => {
    const ref = { playlistId: "pl 1", entryId: "a&b" };
    const q = new URLSearchParams(playlistRefQuery(ref));
    expect(parsePlaylistRef(Object.fromEntries(q))).toEqual(ref);
    expect(playlistRefQuery(undefined)).toBe("");
    expect(parsePlaylistRef({ playlist: "pl" })).toBeUndefined();
  });
});
