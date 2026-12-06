import { episodeCode } from "./episodeLabel";

/** One episode of a season as it sits on disk. */
export interface EpisodeFileRow {
  id: string;
  /** "E03", or "" for an episode without a number. */
  code: string;
  /** The file's path below the season's folder, the whole path when it lies elsewhere. */
  name: string;
}

interface EpisodeLike {
  id?: string;
  filePath?: string;
  indexNumber?: number;
}

/**
 * The files of a season's episodes, named relative to the folder they share:
 * an admin reads off it which file each episode number was given, without the
 * folder repeated on every line. Episodes without a path (no file, or a reader
 * who is not an admin) are left out. The order is the caller's.
 */
export function episodeFileRows(episodes: readonly EpisodeLike[], folderPath?: string | null): EpisodeFileRow[] {
  const prefix = folderPath ? folderPath.replace(/\/+$/, "") + "/" : "";
  const rows: EpisodeFileRow[] = [];
  for (const ep of episodes) {
    if (!ep.id || !ep.filePath) continue;
    const name = prefix && ep.filePath.startsWith(prefix) ? ep.filePath.slice(prefix.length) : ep.filePath;
    rows.push({ id: ep.id, code: episodeCode(null, ep.indexNumber), name });
  }
  return rows;
}
