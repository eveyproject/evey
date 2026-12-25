import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "@evey/store";
import { useMusicQueueStore, type QueueTrack } from "../stores/musicQueue";
import { keepFocusOnNextBar } from "./musicBarFocus";

/**
 * Adds tracks to the queue, at the end or right after the playing track, and
 * says what happened: on a television the queue is behind the bar's button,
 * so the toast is the only sign the press did something.
 */
export function useQueueActions() {
  const { t } = useTranslation();
  const addToQueue = useMusicQueueStore((s) => s.addToQueue);
  const playNext = useMusicQueueStore((s) => s.playNext);
  return useCallback(
    (tracks: QueueTrack[], where: "end" | "next" = "end"): string[] => {
      if (useMusicQueueStore.getState().queue.length === 0) keepFocusOnNextBar();
      const added = where === "next" ? playNext(tracks) : addToQueue(tracks);
      if (added.length === 0) toast.info(t("media.music.alreadyInQueue"));
      else toast.success(t("media.music.addedToQueue", { count: added.length }));
      return added;
    },
    [addToQueue, playNext, t],
  );
}
