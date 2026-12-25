import { useCallback, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "@evey/store";
import { useAddToPlaylist, useCreatePlaylist, useDeletePlaylist, usePlaylistList } from "../api/playlists";
import type { QueueTrack } from "../stores/musicQueue";

/**
 * Keeps the queue as a manual playlist, as the browser's queue does: the
 * playlist is created, then the tracks are added one call each, in queue
 * order - the server keeps the order they arrive in. A playlist whose tracks
 * could not all be added is taken back: half a queue under the queue's name
 * is worse than the error.
 */
export function useSaveQueue() {
  const { t } = useTranslation();
  // This hook words its own failure: the global net stays quiet.
  const createPlaylist = useCreatePlaylist({ ownErrorToast: true });
  const addToPlaylist = useAddToPlaylist({ ownErrorToast: true });
  const deletePlaylist = useDeletePlaylist({ ownErrorToast: true });
  // The names already taken, so the name on offer is a free one.
  const { data: playlists } = usePlaylistList();
  const taken = useMemo(() => (playlists ?? []).map((p) => p.name), [playlists]);
  const [saving, setSaving] = useState(false);
  const save = useCallback(
    async (name: string, tracks: QueueTrack[]): Promise<boolean> => {
      const wanted = name.trim();
      if (!wanted || tracks.length === 0) return false;
      setSaving(true);
      try {
        const created = await createPlaylist.mutateAsync({ name: wanted, type: "manual" });
        try {
          for (const tr of tracks) {
            await addToPlaylist.mutateAsync({ playlistId: created.id, mediaItemId: tr.id, mediaType: "music" });
          }
        } catch (e) {
          await deletePlaylist.mutateAsync(created.id).catch(() => {});
          throw e;
        }
        toast.success(t("media.music.queueSaved", { name: wanted }));
        return true;
      } catch {
        toast.error(t("media.playlist.createError"));
        return false;
      } finally {
        setSaving(false);
      }
    },
    [createPlaylist, addToPlaylist, deletePlaylist, t],
  );
  return { save, saving, taken };
}
