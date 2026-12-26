import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";
import { useAuthStore } from "./auth";
import { useServerListStore } from "./servers";
import { lazyZustandStorage } from "./storage";

// The music queue every client keeps, in ONE place. The phone, the Android
// television and the browser television each had their own copy of these
// rules; the browser's own player (musicPlayer.ts) states them a fourth time
// over track objects instead of an index, and reuses the reducers below so
// the two shapes can never drift apart.

export interface QueueTrack {
  id: string;
  title: string;
  artist: string;
  album: string;
  duration: number;
  coverArtUrl?: string;
}

/**
 * Where the queue was started from, so a mini player can link back to it.
 * The browser and the phone both carry it; the televisions simply leave it
 * null today.
 */
export interface MusicSource {
  type: "album" | "playlist" | "artist";
  id: string;
  label: string;
}

/** A random index other than the current one. A queue of one has none. */
export function randomOtherIndex(length: number, currentIndex: number, random: () => number = Math.random): number {
  if (length <= 1) return currentIndex;
  let idx = currentIndex;
  while (idx === currentIndex) idx = Math.floor(random() * length);
  return idx;
}

/**
 * Where "next" goes: another track under shuffle, the following one in order,
 * and "stop" once the last has finished - which is what tells a bar to stop
 * showing a pause button over silence.
 */
export function nextQueueIndex(
  length: number,
  currentIndex: number,
  shuffle: boolean,
  random: () => number = Math.random,
): number | "stop" {
  if (length === 0) return "stop";
  if (shuffle) return length === 1 ? currentIndex : randomOtherIndex(length, currentIndex, random);
  if (currentIndex < length - 1) return currentIndex + 1;
  return "stop";
}

/**
 * Where "previous" goes. At the head of the queue it stays put: a viewer who
 * presses it once more expects the first track, not silence.
 */
export function previousQueueIndex(
  length: number,
  currentIndex: number,
  shuffle: boolean,
  random: () => number = Math.random,
): number {
  if (length === 0) return currentIndex;
  if (shuffle) return length === 1 ? currentIndex : randomOtherIndex(length, currentIndex, random);
  return currentIndex > 0 ? currentIndex - 1 : currentIndex;
}

/** Dropping one entry, keeping the cursor on the same track where possible. */
export function removeFromQueueAt<T>(queue: T[], currentIndex: number, index: number): { queue: T[]; currentIndex: number } {
  const next = queue.filter((_, i) => i !== index);
  let cursor = currentIndex;
  if (index < currentIndex) cursor--;
  if (index === currentIndex) cursor = Math.min(cursor, next.length - 1);
  return { queue: next, currentIndex: cursor >= 0 ? cursor : -1 };
}

/**
 * The queue with `tracks` inserted at `at` (the end when absent or out of
 * range), skipping a track already queued or repeated in `tracks`. The cursor
 * follows the track it was on, and `added` names what went in, so a caller
 * can take it back out.
 */
export function insertIntoQueue<T extends { id: string }>(
  queue: T[],
  currentIndex: number,
  tracks: T[],
  at?: number,
): { queue: T[]; currentIndex: number; added: string[] } {
  const seen = new Set(queue.map((t) => t.id));
  const fresh: T[] = [];
  for (const t of tracks) {
    if (!t.id || seen.has(t.id)) continue;
    seen.add(t.id);
    fresh.push(t);
  }
  if (fresh.length === 0) return { queue, currentIndex, added: [] };
  const pos = at === undefined || at < 0 || at > queue.length ? queue.length : at;
  return {
    queue: [...queue.slice(0, pos), ...fresh, ...queue.slice(pos)],
    currentIndex: currentIndex >= 0 && pos <= currentIndex ? currentIndex + fresh.length : currentIndex,
    added: fresh.map((t) => t.id),
  };
}

/**
 * The queue with the entry at `from` moved so that it lands at index `to`,
 * the cursor still on the track it was on. Out of range is a no-op.
 */
export function moveInQueueAt<T>(queue: T[], currentIndex: number, from: number, to: number): { queue: T[]; currentIndex: number } {
  if (from < 0 || from >= queue.length || to < 0 || to >= queue.length || from === to) return { queue, currentIndex };
  const next = [...queue];
  const [item] = next.splice(from, 1);
  next.splice(to, 0, item);
  let cursor = currentIndex;
  if (from === currentIndex) cursor = to;
  else if (from < currentIndex && to >= currentIndex) cursor--;
  else if (from > currentIndex && to <= currentIndex) cursor++;
  return { queue: next, currentIndex: cursor };
}

/** Dropping the tracks named, keeping the cursor on the same track where possible. */
export function removeIdsFromQueue<T extends { id: string }>(queue: T[], currentIndex: number, ids: string[]): { queue: T[]; currentIndex: number } {
  const drop = new Set(ids);
  let state = { queue, currentIndex };
  for (let i = queue.length - 1; i >= 0; i--) {
    if (drop.has(queue[i].id)) state = removeFromQueueAt(state.queue, state.currentIndex, i);
  }
  return state;
}

/**
 * A name to offer when the queue is saved as a playlist, so a television can
 * save without a keyboard: the album every track shares, else the artist they
 * share, else nothing - the caller words its own fallback.
 */
export function suggestQueueName(queue: { album?: string; artist?: string }[]): string {
  const shared = (pick: (t: { album?: string; artist?: string }) => string | undefined): string => {
    const first = (pick(queue[0] ?? {}) ?? "").trim();
    return first && queue.every((t) => (pick(t) ?? "").trim() === first) ? first : "";
  };
  return shared((t) => t.album) || shared((t) => t.artist);
}

/**
 * The offered name, made free: a profile cannot hold two playlists of one
 * name, and an album saved twice would be refused. "Record", then "Record 2".
 */
export function uniquePlaylistName(base: string, taken: string[]): string {
  const used = new Set(taken.map((n) => n.trim().toLowerCase()));
  if (!used.has(base.trim().toLowerCase())) return base;
  for (let n = 2; ; n++) {
    const candidate = `${base} ${n}`;
    if (!used.has(candidate.toLowerCase())) return candidate;
  }
}

export interface MusicQueueState {
  queue: QueueTrack[];
  currentIndex: number;
  isPlaying: boolean;
  shuffle: boolean;
  source: MusicSource | null;

  setQueue: (tracks: QueueTrack[], startIndex?: number, source?: MusicSource | null) => void;
  playTrack: (index: number) => void;
  next: () => void;
  previous: () => void;
  // The current track cannot be played: on to the next one, until every track
  // of the queue has failed in a row (server away, session over). trackPlays
  // tells the count to start again.
  skipUnplayable: () => void;
  trackPlays: () => void;
  togglePlay: () => void;
  toggleShuffle: () => void;
  clear: () => void;
  removeFromQueue: (index: number) => void;
  // The queue edited by hand: tracks added at the end or at a position, played
  // right after the current one, moved, taken back out. Adding returns the ids
  // that went in (a track already queued is not queued twice). Adding to an
  // empty queue starts it: nothing else on screen would show it exists.
  addToQueue: (tracks: QueueTrack[], at?: number) => string[];
  playNext: (tracks: QueueTrack[]) => string[];
  moveInQueue: (from: number, to: number) => void;
  removeTracks: (ids: string[]) => void;
  // Empties the queue but the track that is playing, which keeps playing.
  clearUpcoming: () => void;
}

/**
 * One queue store per client, told where to persist. Only the shuffle toggle
 * survives a restart: the tracks themselves are session state, and their
 * shape is not versioned for storage.
 */
export function createMusicQueueStore(storageName: string) {
  let failedInARow = 0;
  const store = create<MusicQueueState>()(
    persist(
      (set, get) => ({
        queue: [],
        currentIndex: -1,
        isPlaying: false,
        shuffle: false,
        source: null,

        setQueue: (tracks, startIndex = 0, source = null) =>
          set({ queue: tracks, currentIndex: startIndex, isPlaying: true, source }),

        playTrack: (index) => {
          const { queue } = get();
          if (index >= 0 && index < queue.length) set({ currentIndex: index, isPlaying: true });
        },

        next: () => {
          const { queue, currentIndex, shuffle } = get();
          const target = nextQueueIndex(queue.length, currentIndex, shuffle);
          if (target === "stop") {
            if (queue.length > 0) set({ isPlaying: false });
            return;
          }
          if (target === currentIndex) return;
          set({ currentIndex: target, isPlaying: true });
        },

        skipUnplayable: () => {
          failedInARow++;
          if (failedInARow < get().queue.length) {
            get().next();
            return;
          }
          failedInARow = 0;
          set({ isPlaying: false });
        },
        trackPlays: () => {
          failedInARow = 0;
        },

        previous: () => {
          const { queue, currentIndex, shuffle } = get();
          const target = previousQueueIndex(queue.length, currentIndex, shuffle);
          if (target === currentIndex) return;
          set({ currentIndex: target, isPlaying: true });
        },

        togglePlay: () => set((s) => ({ isPlaying: !s.isPlaying })),
        toggleShuffle: () => set((s) => ({ shuffle: !s.shuffle })),

        clear: () => set({ queue: [], currentIndex: -1, isPlaying: false, source: null }),

        removeFromQueue: (index) => {
          const { queue, currentIndex, isPlaying } = get();
          const next = removeFromQueueAt(queue, currentIndex, index);
          set({ ...next, isPlaying: isPlaying && next.queue.length > 0 });
        },

        addToQueue: (tracks, at) => {
          const { queue, currentIndex } = get();
          const next = insertIntoQueue(queue, currentIndex, tracks, at);
          if (next.added.length === 0) return [];
          if (queue.length === 0) set({ queue: next.queue, currentIndex: 0, isPlaying: true, source: null });
          else set({ queue: next.queue, currentIndex: next.currentIndex });
          return next.added;
        },

        playNext: (tracks) => get().addToQueue(tracks, get().currentIndex + 1),

        moveInQueue: (from, to) => {
          const { queue, currentIndex } = get();
          set(moveInQueueAt(queue, currentIndex, from, to));
        },

        removeTracks: (ids) => {
          const { queue, currentIndex, isPlaying } = get();
          const next = removeIdsFromQueue(queue, currentIndex, ids);
          if (next.queue.length === 0) set({ queue: [], currentIndex: -1, isPlaying: false, source: null });
          else set({ ...next, isPlaying });
        },

        clearUpcoming: () => {
          const { queue, currentIndex } = get();
          const playing = queue[currentIndex];
          if (playing) set({ queue: [playing], currentIndex: 0 });
        },
      }),
      {
        name: storageName,
        storage: createJSONStorage(() => lazyZustandStorage),
        partialize: (state) => ({ shuffle: state.shuffle }),
      },
    ),
  );
  // The queue belongs to whoever filled it, on the server that serves it: kept
  // past a sign-out or a switch, the next account's player started it alone.
  useAuthStore.subscribe((state, prev) => {
    if (prev.accessToken && (!state.accessToken || state.profileId !== prev.profileId)) store.getState().clear();
  });
  useServerListStore.subscribe((state, prev) => {
    if (prev.activeServerId !== null && state.activeServerId !== prev.activeServerId) store.getState().clear();
  });
  return store;
}

/** A server track, as the queue keeps it. */
export function trackToQueueTrack(t: {
  id?: string;
  title?: string;
  artist?: string;
  album?: string;
  duration?: number;
  coverArtUrl?: string;
}): QueueTrack {
  return {
    id: t.id ?? "",
    title: t.title ?? "",
    artist: t.artist ?? "",
    album: t.album ?? "",
    duration: t.duration ?? 0,
    coverArtUrl: t.coverArtUrl,
  };
}
