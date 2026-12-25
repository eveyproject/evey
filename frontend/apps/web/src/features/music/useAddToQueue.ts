import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { toast, useMusicPlayerStore } from "@evey/store";
import { resolveDragTracks, type MusicDragData } from "./musicDrag";

/**
 * Adds tracks, an album or a playlist to the player's queue, at the end or at
 * a given position, and says what happened.
 */
export function useAddToQueue() {
  const { t } = useTranslation();
  const addToQueue = useMusicPlayerStore((s) => s.addToQueue);
  const removeFromQueue = useMusicPlayerStore((s) => s.removeFromQueue);
  return useCallback(
    async (d: MusicDragData, at?: number | null) => {
      try {
        const tracks = await resolveDragTracks(d);
        const before = new Set(useMusicPlayerStore.getState().queue.map((q) => q.ID));
        const added = addToQueue(tracks, at ?? undefined);
        if (added > 0) {
          // A "+" is one tap away from a slip: the toast takes it back.
          const ids = tracks.map((tr) => tr.ID).filter((id) => !before.has(id));
          toast.success(`${t("media.music.addedToQueue", { count: added })} - ${t("media.music.tapToUndo")}`, {
            duration: 5000,
            onPress: () => ids.forEach((id) => removeFromQueue(id)),
          });
        }
        else toast.info(t("media.music.alreadyInQueue"));
      } catch {
        toast.error(t("media.music.addToQueueFailed"));
      }
    },
    [addToQueue, removeFromQueue, t],
  );
}
