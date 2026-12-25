import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { formatDurationSec } from "@evey/api";
import { suggestQueueName, uniquePlaylistName, useDemoStore } from "@evey/store";
import { useMusicQueueStore } from "./queue";
import { useSaveQueue } from "./useSaveQueue";
import { FocusRoot, setFocus, useBackHandler } from "../tv/focus";
import { Pressable, TextField } from "../components/ui";
import { Icon } from "../components/icons";

const CLOSE_KEY = "music-queue-close";
const SAVE_KEY = "music-queue-save";
const CONFIRM_KEY = "music-queue-save-confirm";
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
  // Saving asks for a name, and a television has no keyboard at hand: the
  // name is offered (the album or the artist the tracks share), the remote
  // lands on the confirm button, and the field is there for who wants another.
  const { save, saving, taken } = useSaveQueue();
  // The demo's playlists are the shared account's: no saving there.
  const demo = useDemoStore((s) => s.demoMode);
  const [naming, setNaming] = useState(false);
  const [name, setName] = useState("");
  const startNaming = () => {
    setName(uniquePlaylistName(suggestQueueName(queue) || t("media.music.queue"), taken));
    setNaming(true);
  };
  const stopNaming = () => {
    setNaming(false);
    void setFocus(SAVE_KEY);
  };
  const confirm = async () => {
    if (saving) return;
    if (await save(name, queue)) stopNaming();
  };
  // Back leaves the naming step first, the panel second.
  useBackHandler(naming ? stopNaming : onClose);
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
            {queue.length > 0 && !demo ? (
              <Pressable className="tv-card queue-pill" focusKey={SAVE_KEY} label={t("media.music.saveQueueAsPlaylist")} onPress={startNaming}>
                {t("common.save")}
              </Pressable>
            ) : null}
            {upcoming.length > 0 ? (
              <Pressable className="tv-card queue-pill" label={t("media.syncplay.clearQueue")} onPress={() => { clearUpcoming(); void setFocus(CLOSE_KEY); }}>
                {t("common.clear")}
              </Pressable>
            ) : null}
            <Pressable className="tv-card queue-pill" focusKey={CLOSE_KEY} autoFocus={upcoming.length === 0} label={t("common.close")} onPress={onClose}>
              {t("common.close")}
            </Pressable>
          </div>

          {naming ? (
            <FocusRoot className="queue-save">
              <span className="queue-label">{t("media.music.createPlaylistPrompt")}</span>
              <TextField value={name} onChange={setName} placeholder={t("media.music.createPlaylistPrompt")} onSubmit={() => void setFocus(CONFIRM_KEY)} />
              <div className="queue-save-actions">
                <Pressable className="tv-card queue-pill primary" focusKey={CONFIRM_KEY} autoFocus label={t("media.music.saveQueueAsPlaylist")} onPress={() => void confirm()}>
                  {t("media.music.saveQueueAsPlaylist")}
                </Pressable>
                <Pressable className="tv-card queue-pill" label={t("common.cancel")} onPress={stopNaming}>
                  {t("common.cancel")}
                </Pressable>
              </div>
            </FocusRoot>
          ) : null}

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
