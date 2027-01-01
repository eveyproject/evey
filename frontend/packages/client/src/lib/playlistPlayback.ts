import {
  libraryServiceGetMediaItem,
  libraryServiceListMediaItems,
  playbackServiceGetSeriesPlayTarget,
  type V1MediaItem,
} from "@evey/api";
import { compareEpisodeIndex } from "./playTarget";

// Playing a playlist's videos one after the other. A series or a season is ONE
// entry of the playlist and stands for its episodes, so a place in the
// playlist is the title playing plus the entry it came from: the same episode
// can be there on its own and through its series.

/** Carried by the player's route, so a reload keeps the playlist. */
export interface PlaylistRef {
  playlistId: string;
  entryId: string;
}

export interface PlaylistPlace {
  item: V1MediaItem & { id: string };
  entryId: string;
}

export interface PlaylistNeighbours {
  previous: PlaylistPlace | null;
  next: PlaylistPlace | null;
}

export function parsePlaylistRef(raw: { playlist?: unknown; entry?: unknown } | undefined): PlaylistRef | undefined {
  const playlistId = raw?.playlist;
  const entryId = raw?.entry;
  if (typeof playlistId !== "string" || !playlistId || typeof entryId !== "string" || !entryId) return undefined;
  return { playlistId, entryId };
}

export function playlistRefParams(ref: PlaylistRef | undefined): Record<string, string> {
  return ref ? { playlist: ref.playlistId, entry: ref.entryId } : {};
}

/** "playlist=a&entry=b", or "" outside a playlist - ready to append to a path with "?". */
export function playlistRefQuery(ref: PlaylistRef | undefined): string {
  return new URLSearchParams(playlistRefParams(ref)).toString();
}

type Step = 1 | -1;
type Playable = PlaylistPlace["item"];

const CHILDREN_PAGE_SIZE = 500;

const hasId = (item: V1MediaItem | null | undefined): item is Playable => !!item?.id;

// Deleted, or hidden from this profile: the playlist goes on without it. Any
// other failure is the network's and is thrown, so the query is retried.
async function unlessGone<T>(request: Promise<T>): Promise<T | null> {
  try {
    return await request;
  } catch (err) {
    const status = (err as { httpStatus?: number } | null)?.httpStatus;
    if (status === 403 || status === 404) return null;
    throw err;
  }
}

async function children(parentId: string, signal?: AbortSignal): Promise<Playable[]> {
  const res = await unlessGone(libraryServiceListMediaItems({ parentId, "pagination.pageSize": CHILDREN_PAGE_SIZE }, signal));
  return (res?.items ?? []).filter(hasId);
}

async function episodesOf(parentId: string, signal?: AbortSignal): Promise<Playable[]> {
  return (await children(parentId, signal)).filter((c) => c.type === "MEDIA_ITEM_TYPE_EPISODE").sort(compareEpisodeIndex);
}

// Season 0 is the specials: after the numbered seasons, not before the pilot.
const seasonRank = (s: V1MediaItem) => s.indexNumber || Number.MAX_SAFE_INTEGER;

/** The seasons an entry stands for, in playing order; none for a film or an episode. */
async function seasonIds(entry: Playable, signal?: AbortSignal): Promise<string[]> {
  if (entry.type === "MEDIA_ITEM_TYPE_SEASON") return [entry.id];
  if (entry.type !== "MEDIA_ITEM_TYPE_SERIES") return [];
  return (await children(entry.id, signal))
    .filter((c) => c.type === "MEDIA_ITEM_TYPE_SEASON")
    .sort((a, b) => seasonRank(a) - seasonRank(b))
    .map((s) => s.id);
}

async function firstOrLastEpisode(seasons: string[], step: Step, signal?: AbortSignal): Promise<Playable | null> {
  for (const season of step > 0 ? seasons : [...seasons].reverse()) {
    const episodes = await episodesOf(season, signal);
    const found = episodes[step > 0 ? 0 : episodes.length - 1];
    if (found) return found;
  }
  return null;
}

/** The episode before the first one of a season and the one after its last, in the other seasons of its series. */
export async function findSeasonNeighbours(seasonId: string, signal?: AbortSignal): Promise<{ previous: Playable | null; next: Playable | null }> {
  const season = await unlessGone(libraryServiceGetMediaItem(seasonId, signal));
  if (!season?.parentId) return { previous: null, next: null };
  // By number, specials first, as the server orders them for a cast and for
  // the episode it prepares ahead.
  const seasons = (await children(season.parentId, signal))
    .filter((c) => c.type === "MEDIA_ITEM_TYPE_SEASON")
    .sort((a, b) => (a.indexNumber ?? 0) - (b.indexNumber ?? 0))
    .map((s) => s.id);
  const at = seasons.indexOf(seasonId);
  if (at < 0) return { previous: null, next: null };
  const [previous, next] = await Promise.all([
    firstOrLastEpisode(seasons.slice(0, at), -1, signal),
    firstOrLastEpisode(seasons.slice(at + 1), 1, signal),
  ]);
  return { previous, next };
}

/** What an entry starts on: forward, where this profile is in the series; backward, its last episode. */
async function openEntry(entryId: string, step: Step, profileId: string | undefined, signal?: AbortSignal): Promise<Playable | null> {
  const entry = await unlessGone(libraryServiceGetMediaItem(entryId, signal));
  if (!hasId(entry)) return null;
  switch (entry.type) {
    case "MEDIA_ITEM_TYPE_MOVIE":
    case "MEDIA_ITEM_TYPE_EPISODE":
      return entry;
    case "MEDIA_ITEM_TYPE_SEASON": {
      const episodes = await episodesOf(entry.id, signal);
      if (step < 0) return episodes[episodes.length - 1] ?? null;
      return episodes.find((e) => !e.userData?.played) ?? episodes[0] ?? null;
    }
    case "MEDIA_ITEM_TYPE_SERIES": {
      if (step > 0) {
        const target = await unlessGone(playbackServiceGetSeriesPlayTarget(entry.id, profileId ? { profileId } : undefined, signal));
        // Read again: the answer names neither the show nor the season.
        const episode = hasId(target?.item) ? await unlessGone(libraryServiceGetMediaItem(target.item.id, signal)) : null;
        if (hasId(episode)) return episode;
      }
      return firstOrLastEpisode(await seasonIds(entry, signal), step, signal);
    }
    default:
      return null;
  }
}

async function firstPlayable(entryIds: string[], from: number, step: Step, profileId: string | undefined, signal?: AbortSignal): Promise<PlaylistPlace | null> {
  for (let i = from; i >= 0 && i < entryIds.length; i += step) {
    const item = await openEntry(entryIds[i], step, profileId, signal);
    if (item) return { item, entryId: entryIds[i] };
  }
  return null;
}

/** Where playing the playlist begins: at an entry, or at the first one that plays. */
export function findPlaylistStart(entryIds: string[], fromEntryId: string | undefined, profileId: string | undefined, signal?: AbortSignal): Promise<PlaylistPlace | null> {
  const from = fromEntryId ? entryIds.indexOf(fromEntryId) : 0;
  return firstPlayable(entryIds, Math.max(0, from), 1, profileId, signal);
}

/** The titles before and after the one playing. */
export async function findPlaylistNeighbours(entryIds: string[], entryId: string, mediaId: string, profileId: string | undefined, signal?: AbortSignal): Promise<PlaylistNeighbours> {
  const at = entryIds.indexOf(entryId);
  // The entry left the playlist while it played: nothing to follow.
  if (at < 0) return { previous: null, next: null };

  let seasons: string[] = [];
  let season = -1;
  let episodes: Playable[] = [];
  if (entryId !== mediaId) {
    const [entry, playing] = await Promise.all([
      unlessGone(libraryServiceGetMediaItem(entryId, signal)),
      unlessGone(libraryServiceGetMediaItem(mediaId, signal)),
    ]);
    if (hasId(entry) && playing?.parentId) {
      seasons = await seasonIds(entry, signal);
      season = seasons.indexOf(playing.parentId);
      if (season >= 0) episodes = await episodesOf(playing.parentId, signal);
    }
  }
  const episode = episodes.findIndex((e) => e.id === mediaId);

  const towards = async (step: Step): Promise<PlaylistPlace | null> => {
    if (episode >= 0) {
      const sibling = episodes[episode + step];
      const item = sibling ?? (await firstOrLastEpisode(step > 0 ? seasons.slice(season + 1) : seasons.slice(0, season), step, signal));
      if (item) return { item, entryId };
    }
    return firstPlayable(entryIds, at + step, step, profileId, signal);
  };
  const [previous, next] = await Promise.all([towards(-1), towards(1)]);
  return { previous, next };
}
