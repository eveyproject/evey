import { useCallback, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { playlistServiceGetPlaylistItems } from "@evey/api";
import { useAuthStore } from "@evey/store";
import { findPlaylistNeighbours, findPlaylistStart, type PlaylistPlace, type PlaylistRef } from "../lib/playlistPlayback";

const isVideo = (mediaType: string | undefined) => mediaType !== "music";

/** What plays before and after `mediaId` in the playlist it was started from. */
export function usePlaylistNeighbours(ref: PlaylistRef | undefined, mediaId: string | undefined) {
  const profileId = useAuthStore((s) => s.profileId) ?? undefined;
  const { data } = useQuery({
    queryKey: ["playlist-neighbours", ref?.playlistId, ref?.entryId, mediaId, profileId],
    enabled: !!ref && !!mediaId,
    // Read again for each title: the playlist can change while one plays.
    staleTime: 60_000,
    queryFn: async ({ signal }) => {
      const res = await playlistServiceGetPlaylistItems(ref!.playlistId, undefined, signal);
      const entryIds = (res.items ?? []).filter((it) => isVideo(it.mediaType)).map((it) => it.mediaItemId ?? "").filter(Boolean);
      return findPlaylistNeighbours(entryIds, ref!.entryId, mediaId!, profileId, signal);
    },
  });
  const previous = ref ? data?.previous ?? null : null;
  const next = ref ? data?.next ?? null : null;

  // The place of a title the player moves to. One picked in the episode list
  // stays in the entry playing.
  const refFor = useCallback((id: string): PlaylistRef | undefined => {
    if (!ref) return undefined;
    const place = [next, previous].find((p) => p?.item.id === id);
    return { playlistId: ref.playlistId, entryId: place?.entryId ?? ref.entryId };
  }, [ref, next, previous]);

  return { previous, next, refFor };
}

/** Starts a playlist's videos, from the first one or from an entry. */
export function usePlayPlaylist({ playlistId, items, onPlay, onEmpty, onError }: {
  playlistId: string;
  items: { media_item_id: string; media_type?: string }[];
  onPlay: (place: PlaylistPlace, ref: PlaylistRef) => void;
  /** Nothing in there can be played any more. */
  onEmpty: () => void;
  onError: () => void;
}) {
  const profileId = useAuthStore((s) => s.profileId) ?? undefined;
  const [pending, setPending] = useState(false);
  const busy = useRef(false);
  const play = async (fromEntryId?: string) => {
    if (busy.current) return;
    busy.current = true;
    setPending(true);
    try {
      const entryIds = items.filter((it) => isVideo(it.media_type)).map((it) => it.media_item_id);
      const place = await findPlaylistStart(entryIds, fromEntryId, profileId);
      if (place) onPlay(place, { playlistId, entryId: place.entryId });
      else onEmpty();
    } catch {
      onError();
    } finally {
      busy.current = false;
      setPending(false);
    }
  };
  return { play, pending };
}
