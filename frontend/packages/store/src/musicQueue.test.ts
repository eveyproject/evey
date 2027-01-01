import { describe, expect, it } from "vitest";
import { useAuthStore } from "./auth";
import { useMusicPlayerStore, type MusicTrack } from "./musicPlayer";
import { useServerListStore } from "./servers";
import {
  createMusicQueueStore,
  insertIntoQueue,
  moveInQueueAt,
  nextQueueIndex,
  previousQueueIndex,
  randomOtherIndex,
  removeFromQueueAt,
  removeIdsFromQueue,
  suggestQueueName,
  uniquePlaylistName,
  type QueueTrack,
} from "./musicQueue";

// One set of rules for the four players. Each case here was a behaviour one
// client had and another did not.
describe("queue rules", () => {
  it("stops after the last track instead of looping", () => {
    expect(nextQueueIndex(3, 1, false)).toBe(2);
    expect(nextQueueIndex(3, 2, false)).toBe("stop");
    expect(nextQueueIndex(0, -1, false)).toBe("stop");
  });

  it("shuffle never picks the track that is playing, and a queue of one stays", () => {
    for (let i = 0; i < 50; i++) expect(nextQueueIndex(4, 2, true)).not.toBe(2);
    expect(nextQueueIndex(1, 0, true)).toBe(0);
    expect(previousQueueIndex(1, 0, true)).toBe(0);
  });

  it("previous stays on the first track rather than falling off the head", () => {
    expect(previousQueueIndex(3, 1, false)).toBe(0);
    expect(previousQueueIndex(3, 0, false)).toBe(0);
  });

  it("removing an entry keeps the cursor on the same track", () => {
    expect(removeFromQueueAt(["a", "b", "c"], 2, 0)).toEqual({ queue: ["b", "c"], currentIndex: 1 });
    expect(removeFromQueueAt(["a", "b", "c"], 1, 1)).toEqual({ queue: ["a", "c"], currentIndex: 1 });
    expect(removeFromQueueAt(["a"], 0, 0)).toEqual({ queue: [], currentIndex: -1 });
  });

  it("randomOtherIndex is bounded and never the current one", () => {
    const seq = [0, 0.99, 0.5];
    let i = 0;
    const idx = randomOtherIndex(3, 1, () => seq[i++ % seq.length]);
    expect(idx).toBeGreaterThanOrEqual(0);
    expect(idx).toBeLessThan(3);
    expect(idx).not.toBe(1);
  });
});

const tr = (id: string): QueueTrack => ({ id, title: id, artist: "", album: "", duration: 0 });
const ids = (q: { id: string }[]) => q.map((t) => t.id).join("");

describe("queue edited by hand", () => {
  it("adds at the end, skips what is already queued, and says what went in", () => {
    const r = insertIntoQueue([tr("a"), tr("b")], 0, [tr("b"), tr("c"), tr("c"), tr("d")]);
    expect(ids(r.queue)).toBe("abcd");
    expect(r.added).toEqual(["c", "d"]);
    expect(r.currentIndex).toBe(0);
  });

  it("inserting before the playing track keeps the cursor on it", () => {
    const r = insertIntoQueue([tr("a"), tr("b")], 1, [tr("x"), tr("y")], 0);
    expect(ids(r.queue)).toBe("xyab");
    expect(r.currentIndex).toBe(3);
    expect(insertIntoQueue([tr("a"), tr("b")], 0, [tr("x")], 1).currentIndex).toBe(0);
  });

  it("moving a track keeps the cursor on the one that is playing", () => {
    const q = [tr("a"), tr("b"), tr("c"), tr("d")];
    expect(moveInQueueAt(q, 1, 1, 3)).toMatchObject({ currentIndex: 3 });
    expect(ids(moveInQueueAt(q, 1, 1, 3).queue)).toBe("acdb");
    expect(moveInQueueAt(q, 1, 0, 2).currentIndex).toBe(0);
    expect(moveInQueueAt(q, 1, 3, 0).currentIndex).toBe(2);
    expect(moveInQueueAt(q, 1, 2, 3).currentIndex).toBe(1);
    expect(moveInQueueAt(q, 1, 0, 9).queue).toBe(q);
  });

  it("taking tracks back out keeps the cursor on the same track", () => {
    const r = removeIdsFromQueue([tr("a"), tr("b"), tr("c"), tr("d")], 2, ["a", "d"]);
    expect(ids(r.queue)).toBe("bc");
    expect(r.currentIndex).toBe(1);
  });

  it("the store: play next lands after the current track, and an add can be undone", () => {
    const store = createMusicQueueStore("test-queue-edit");
    store.getState().setQueue([tr("a"), tr("b"), tr("c")], 1);
    expect(store.getState().playNext([tr("x"), tr("b")])).toEqual(["x"]);
    expect(ids(store.getState().queue)).toBe("abxc");
    const added = store.getState().addToQueue([tr("y"), tr("z")]);
    expect(ids(store.getState().queue)).toBe("abxcyz");
    store.getState().removeTracks(added);
    expect(ids(store.getState().queue)).toBe("abxc");
    expect(store.getState().currentIndex).toBe(1);
    store.getState().moveInQueue(3, 2);
    expect(ids(store.getState().queue)).toBe("abcx");
    store.getState().clearUpcoming();
    expect(ids(store.getState().queue)).toBe("b");
    expect(store.getState().currentIndex).toBe(0);
  });

  it("the store: an unplayable track gives way to the next, and a queue that only fails stops", () => {
    const store = createMusicQueueStore("test-queue-unplayable");
    store.getState().setQueue([tr("a"), tr("b"), tr("c")], 0);
    store.getState().skipUnplayable();
    expect(store.getState()).toMatchObject({ currentIndex: 1, isPlaying: true });
    store.getState().trackPlays();
    store.getState().toggleShuffle();
    store.getState().skipUnplayable();
    store.getState().skipUnplayable();
    expect(store.getState().isPlaying).toBe(true);
    store.getState().skipUnplayable();
    expect(store.getState().isPlaying).toBe(false);
  });

  it("the store: adding to an empty queue starts it, and undoing that empties it", () => {
    const store = createMusicQueueStore("test-queue-empty");
    const added = store.getState().addToQueue([tr("a"), tr("b")]);
    expect(store.getState()).toMatchObject({ currentIndex: 0, isPlaying: true });
    store.getState().removeTracks(added);
    expect(store.getState()).toMatchObject({ queue: [], currentIndex: -1, isPlaying: false });
  });

  it("suggests a playlist name: the shared album, else the shared artist, else none", () => {
    const t = (album: string, artist: string) => ({ album, artist });
    expect(suggestQueueName([t("Record", "Band"), t("Record", "Guest")])).toBe("Record");
    expect(suggestQueueName([t("One", "Band"), t("Two", "Band")])).toBe("Band");
    expect(suggestQueueName([t("One", "Band"), t("Two", "Other")])).toBe("");
    expect(suggestQueueName([t("", ""), t("", "")])).toBe("");
    expect(suggestQueueName([])).toBe("");
  });

  it("makes the offered playlist name free of the ones already taken", () => {
    expect(uniquePlaylistName("Record", [])).toBe("Record");
    expect(uniquePlaylistName("Record", ["Other"])).toBe("Record");
    expect(uniquePlaylistName("Record", ["record "])).toBe("Record 2");
    expect(uniquePlaylistName("Record", ["Record", "Record 2"])).toBe("Record 3");
  });
});

describe("whose queue it is", () => {
  const track = { id: "t1", title: "T", artist: "A", album: "B", duration: 60 };
  const jwt = (profile: string, n = 0) => `h.${btoa(JSON.stringify({ profile_id: profile, n }))}.s`;

  it("empties on a sign-out, a profile switch and a server switch, not on a token renewal", () => {
    const queue = createMusicQueueStore("whose-queue");
    const fill = () => {
      queue.getState().setQueue([track]);
      useMusicPlayerStore.getState().play({ ID: "t1" } as MusicTrack);
    };
    const held = () => [queue.getState().queue.length, useMusicPlayerStore.getState().playing !== null];
    useAuthStore.getState().setTokens(jwt("p1"));
    fill();
    useAuthStore.getState().setTokens(jwt("p1", 1));
    expect(held()).toEqual([1, true]);
    useAuthStore.getState().setTokens(jwt("p2"));
    expect(held()).toEqual([0, false]);
    fill();
    useAuthStore.getState().logout();
    expect(held()).toEqual([0, false]);
    expect(queue.getState().isPlaying).toBe(false);

    useServerListStore.setState({ activeServerId: "a" });
    fill();
    useServerListStore.setState({ activeServerId: "b" });
    expect(queue.getState().queue).toHaveLength(0);
    useServerListStore.setState({ activeServerId: null });
  });

  it("removing a track from a paused queue does not start the music", () => {
    const queue = createMusicQueueStore("paused-queue");
    queue.getState().setQueue([track, { ...track, id: "t2" }]);
    queue.getState().togglePlay();
    queue.getState().removeFromQueue(1);
    expect(queue.getState().isPlaying).toBe(false);
  });
});
