import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "@evey/store";
import { useMusicQueueStore, type QueueTrack } from "./queue";
import { keepFocusOnNextBar } from "./barFocus";

/**
 * Adds tracks to the end of the queue and says what happened: the queue is
 * behind the bar's button, so the toast is the only sign the press worked.
 */
export function useQueueActions() {
  const { t } = useTranslation();
  const addToQueue = useMusicQueueStore((s) => s.addToQueue);
  return useCallback(
    (tracks: QueueTrack[]): string[] => {
      if (useMusicQueueStore.getState().queue.length === 0) keepFocusOnNextBar();
      const added = addToQueue(tracks);
      if (added.length === 0) toast.info(t("media.music.alreadyInQueue"));
      else toast.success(t("media.music.addedToQueue", { count: added.length }));
      return added;
    },
    [addToQueue, t],
  );
}
