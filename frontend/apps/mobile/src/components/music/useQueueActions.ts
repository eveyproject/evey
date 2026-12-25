import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "@evey/store";
import { useMusicQueueStore, type QueueTrack } from "../../stores/musicQueue";

/**
 * Adds tracks to the queue, at the end or right after the playing track, and
 * says what happened. The toast takes the addition back when tapped: one tap
 * queues a whole album, so one tap has to be able to undo it.
 */
export function useQueueActions() {
  const { t } = useTranslation();
  const addToQueue = useMusicQueueStore((s) => s.addToQueue);
  const playNext = useMusicQueueStore((s) => s.playNext);
  const removeTracks = useMusicQueueStore((s) => s.removeTracks);
  return useCallback(
    (tracks: QueueTrack[], where: "end" | "next" = "end"): string[] => {
      const added = where === "next" ? playNext(tracks) : addToQueue(tracks);
      if (added.length === 0) {
        toast.info(t("media.music.alreadyInQueue"));
        return added;
      }
      toast.success(`${t("media.music.addedToQueue", { count: added.length })} - ${t("media.music.tapToUndo")}`, {
        duration: 5000,
        onPress: () => removeTracks(added),
      });
      return added;
    },
    [addToQueue, playNext, removeTracks, t],
  );
}
