import { useCallback } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  useLibraryServiceListMediaItems,
  type V1MediaItem,
} from "@evey/api";

import { useUpNextCountdown } from "./useUpNextCountdown";
import { usePlaylistNeighbours } from "./usePlaylistPlayback";
import { compareEpisodeIndex } from "../lib/playTarget";
import { findSeasonNeighbours, type PlaylistRef } from "../lib/playlistPlayback";

interface UseNextEpisodeArgs {
  media: V1MediaItem | undefined;
  currentTime: number;
  duration: number;
  onNavigate: (episodeId: string) => void;
  // Per-profile preference (player.settings.autoplayNext). When false, the
  // "up next" card still appears and stays put - it just never counts down
  // or navigates on its own; only playNow/playPrevious move to another
  // episode. Defaults to true, the behaviour every player had before the
  // preference existed.
  autoAdvance?: boolean;
  // Nobody answered the "still watching?" card in time: leave the player.
  onStillWatchingTimeout?: () => void;
  // Started from a playlist: its order decides what comes before and after,
  // for a film as for an episode.
  playlist?: PlaylistRef;
}

export function useNextEpisode({
  media,
  currentTime,
  duration,
  onNavigate,
  autoAdvance = true,
  onStillWatchingTimeout,
  playlist,
}: UseNextEpisodeArgs) {
  const neighbours = usePlaylistNeighbours(playlist, media?.id);
  const isEpisode = !playlist && media?.type === "MEDIA_ITEM_TYPE_EPISODE";
  const parentId = media?.parentId;

  const { data: siblingResponse } = useLibraryServiceListMediaItems(
    isEpisode && parentId
      ? {
          parentId,
          type: "MEDIA_ITEM_TYPE_EPISODE",
          "pagination.pageSize": 500,
        }
      : undefined,
    { query: { enabled: isEpisode && !!parentId } },
  );

  const siblings = siblingResponse?.items
    ?.slice()
    .sort(compareEpisodeIndex);

  const index = siblings && media?.id ? siblings.findIndex((e) => e.id === media.id) : -1;
  const atSeasonEdge = !!siblings && index >= 0 && (index === 0 || index === siblings.length - 1);

  // The first and the last episode of a season lead into the seasons around
  // it. Asked only there: every other episode has its neighbours at hand.
  const { data: otherSeasons } = useQuery({
    queryKey: ["season-neighbours", parentId],
    enabled: isEpisode && !!parentId && atSeasonEdge,
    staleTime: 60_000,
    queryFn: ({ signal }) => findSeasonNeighbours(parentId!, signal),
  });

  const nextEpisode = (() => {
    if (playlist) return neighbours.next?.item ?? null;
    if (!siblings || index < 0) return null;
    return siblings[index + 1] ?? otherSeasons?.next ?? null;
  })();

  // Manual "previous episode" control (see task item 2): the auto-advance only ever
  // goes forward, so this is computed independently and never drives the countdown.
  const previousEpisode = (() => {
    if (playlist) return neighbours.previous?.item ?? null;
    if (!siblings || index < 0) return null;
    return siblings[index - 1] ?? otherSeasons?.previous ?? null;
  })();

  const { visible, ended, countdown, stillWatching, playNow, cancel } = useUpNextCountdown({
    nextEpisodeId: nextEpisode?.id,
    currentTime,
    duration,
    onPlay: onNavigate,
    autoAdvance,
    onStillWatchingTimeout,
  });

  const playPrevious = useCallback(() => {
    if (previousEpisode?.id) onNavigate(previousEpisode.id);
  }, [previousEpisode, onNavigate]);

  return {
    visible,
    ended,
    countdown,
    stillWatching,
    nextEpisode,
    previousEpisode,
    inPlaylist: !!playlist,
    playlistRefFor: neighbours.refFor,
    playNow,
    playPrevious,
    cancel,
  };
}
