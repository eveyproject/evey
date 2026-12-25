import { episodeLabel, type V1MediaItem } from "@evey/api";

type Translate = (key: string, options?: Record<string, unknown>) => string;

/** The title announced by the "up next" card. In a series its name is obvious
 *  and left out; in a playlist what follows may be a film or another show. */
export function upNextLine(
  next: Pick<V1MediaItem, "title" | "type" | "indexNumber" | "seasonIndexNumber" | "seriesTitle">,
  inPlaylist: boolean,
  t: Translate,
): string {
  if (inPlaylist && next.type !== "MEDIA_ITEM_TYPE_EPISODE") return next.title ?? "";
  if (next.indexNumber == null) return [t("player.nextEpisodeOverlay.nextEpisode"), next.title].filter(Boolean).join(" · ");
  return (
    episodeLabel({
      seriesTitle: inPlaylist ? next.seriesTitle : undefined,
      seasonNumber: next.seasonIndexNumber,
      episodeNumber: next.indexNumber,
      title: next.title,
    }) || t("player.nextEpisodeOverlay.episode", { number: next.indexNumber })
  );
}
