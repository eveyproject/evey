import { useRef } from "react";
import { useTranslation } from "react-i18next";
import { formatDurationSec } from "@evey/api";
import { useMusicQueueStore } from "./queue";
import { FocusRoot, setFocus, useBackHandler } from "../tv/focus";
import { Pressable } from "../components/ui";
import { Icon } from "../components/icons";

const CLOSE_KEY = "music-queue-close";
const removeKey = (id: string) => `music-queue-remove-${id}`;

// The queue on the television: what plays, what comes next, and the browser
// queue's three edits (move, remove, clear) done with a remote. The remote has
// no drag, so a row carries its own up, down and remove, one press to the
// right; a moved row keeps the focus, so the same button walks it all the way.
export function MusicQueue({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const queue = useMusicQueueStore((s) => s.queue);
  const currentIndex = useMusicQueueStore((s) => s.currentIndex);
  const playTrack = useMusicQueueStore((s) => s.playTrack);
  const moveInQueue = useMusicQueueStore((s) => s.moveInQueue);
  const removeFromQueue = useMusicQueueStore((s) => s.removeFromQueue);
  const clearUpcoming = useMusicQueueStore((s) => s.clearUpcoming);
  useBackHandler(onClose);
  // The row that opens under the remote is chosen once: were it "the first
  // row", a track moved to the top would steal the focus from its own button.
  const firstId = useRef(queue[currentIndex + 1]?.id);

  const current = currentIndex >= 0 && currentIndex < queue.length ? queue[currentIndex] : null;
  const base = currentIndex + 1;
  const upcoming = queue.slice(base);
  const total = queue.reduce((sum, tr) => sum + (tr.duration || 0), 0);

  const remove = (i: number) => {
    // The focused button goes with its row: hand the remote to the row that
    // takes its place, or to Close when it was the last.
    const heir = upcoming[i + 1] ?? upcoming[i - 1];
    removeFromQueue(base + i);
    void setFocus(heir ? removeKey(heir.id) : CLOSE_KEY);
  };

  return (
    <div className="modal-backdrop queue-backdrop" onClick={onClose}>
      <FocusRoot autoFocus boundary className="queue-panel">
        <div className="queue-inner" onClick={(e) => e.stopPropagation()}>
          <div className="queue-head">
            <div className="queue-names">
              <h2 className="queue-title">{t("media.music.queue")}</h2>
              <p className="queue-count">
                {t("media.music.trackCount", { count: queue.length })}
                {total > 0 ? ` · ${formatDurationSec(total)}` : ""}
              </p>
            </div>
            {upcoming.length > 0 ? (
              <Pressable className="tv-card queue-pill" label={t("media.syncplay.clearQueue")} onPress={() => { clearUpcoming(); void setFocus(CLOSE_KEY); }}>
                {t("common.clear")}
              </Pressable>
            ) : null}
            <Pressable className="tv-card queue-pill" focusKey={CLOSE_KEY} autoFocus={upcoming.length === 0} label={t("common.close")} onPress={onClose}>
              {t("common.close")}
            </Pressable>
          </div>

          {current ? (
            <div className="queue-now">
              <span className="queue-label accent">{t("player.nowPlaying")}</span>
              <span className="queue-now-title">{current.title || "-"}</span>
              <span className="queue-row-artist">{current.artist || "-"}</span>
            </div>
          ) : null}

          {upcoming.length === 0 ? (
            <div className="queue-empty">
              <Icon name="menu" size={48} />
              <p className="queue-empty-title">{t("media.music.queueEmptyTitle")}</p>
              <p className="queue-empty-hint">{t("media.music.queueEmptyHintTv")}</p>
            </div>
          ) : (
            <>
              <span className="queue-label queue-next">{t("media.music.nextUp")}</span>
              <div className="queue-list">
                {upcoming.map((tr, i) => {
                  const title = tr.title || "-";
                  return (
                    <div key={tr.id} className="queue-row">
                      <Pressable className="tv-card queue-row-main" autoFocus={tr.id === firstId.current} label={[title, tr.artist].filter(Boolean).join(", ")} onPress={() => playTrack(base + i)}>
                        <span className="queue-row-title">{title}</span>
                        <span className="queue-row-artist">{tr.artist || "-"}</span>
                      </Pressable>
                      {i > 0 ? (
                        <Pressable className="queue-btn" label={`${t("media.syncplay.moveUp")}: ${title}`} onPress={() => moveInQueue(base + i, base + i - 1)}>
                          <Icon name="arrow-up" size={22} />
                        </Pressable>
                      ) : <span className="queue-btn off" />}
                      {i < upcoming.length - 1 ? (
                        <Pressable className="queue-btn" label={`${t("media.syncplay.moveDown")}: ${title}`} onPress={() => moveInQueue(base + i, base + i + 1)}>
                          <Icon name="arrow-down" size={22} />
                        </Pressable>
                      ) : <span className="queue-btn off" />}
                      <Pressable className="queue-btn" focusKey={removeKey(tr.id)} label={`${t("media.music.removeFromQueue")}: ${title}`} onPress={() => remove(i)}>
                        <Icon name="close" size={22} />
                      </Pressable>
                    </div>
                  );
                })}
              </div>
            </>
          )}
        </div>
      </FocusRoot>
    </div>
  );
}
