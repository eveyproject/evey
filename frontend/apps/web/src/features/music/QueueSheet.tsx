import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { formatDurationSec } from "@evey/api";
import { toast, useMusicPlayerStore } from "@evey/store";
import { ChevronDown, ListMusic, Play, Save } from "lucide-react";
import { ICON } from "@/constants/iconSizes";
import { useAddToPlaylist, useCreatePlaylist } from "@/features/playlist/api";
import { useDemoLock } from "@/hooks/useDemoMode";
import { QueueList } from "./QueueList";
import { setQueueSheetOpen, useQueueSheetOpen } from "./queueSheet";

// The queue as a screen of its own, for a phone-width browser: the column of
// the wide layout has no room there, and a popover over the mini player is too
// small to drag in. Same list, same store; the actions are spelled out.
// `className` places it: over the whole page, or over what the mini player
// leaves free.
export function QueueSheet({ className }: { className: string }) {
  // Closed, it mounts nothing: the player it sits in renders on every page.
  return useQueueSheetOpen() ? <QueueSheetBody className={className} /> : null;
}

function QueueSheetBody({ className }: { className: string }) {
  const { t } = useTranslation();
  const { lock } = useDemoLock();
  const queue = useMusicPlayerStore((s) => s.queue);
  const playing = useMusicPlayerStore((s) => s.playing);
  const play = useMusicPlayerStore((s) => s.play);
  const clearQueue = useMusicPlayerStore((s) => s.clearQueue);
  const createPlaylist = useCreatePlaylist({ ownErrorToast: true });
  const addToPlaylist = useAddToPlaylist({ ownErrorToast: true });
  const [naming, setNaming] = useState(false);
  const [name, setName] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setQueueSheetOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const total = queue.reduce((sum, tr) => sum + (tr.Duration || 0), 0);
  const wanted = name.trim();

  async function save() {
    if (!wanted) return;
    setSaving(true);
    try {
      const created = await createPlaylist.mutateAsync({ name: wanted, type: "manual" });
      // One call per track, in queue order: the server keeps the order they
      // arrive in.
      for (const track of queue) {
        await addToPlaylist.mutateAsync({ playlistId: created.id, mediaItemId: track.ID, mediaType: "music" });
      }
      toast.success(t("media.music.queueSaved", { name: wanted }));
      setNaming(false);
      setName("");
    } catch {
      toast.error(t("media.playlist.createError"));
    } finally {
      setSaving(false);
    }
  }

  const pill =
    "shrink-0 inline-flex items-center gap-1.5 min-h-10 px-3.5 rounded-full text-sm font-semibold border-none cursor-pointer bg-[var(--surface-raised)] text-[var(--text)] disabled:opacity-50 disabled:cursor-default";

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t("media.music.queue")}
      data-testid="queue-sheet"
      className={`sm:hidden flex flex-col bg-[var(--bg)] ${className}`}
    >
      <div className="flex items-center gap-2 px-3 pt-[calc(0.75rem+env(safe-area-inset-top))] pb-2">
        <button
          type="button"
          onClick={() => setQueueSheetOpen(false)}
          aria-label={t("common.aria.close")}
          className="tap-target shrink-0 flex items-center justify-center bg-transparent border-none cursor-pointer text-[var(--text)]"
        >
          <ChevronDown size={ICON.lg} aria-hidden="true" />
        </button>
        <div className="flex-1 min-w-0">
          <h2 className="text-xl font-bold leading-tight truncate text-[var(--text)]">{t("media.music.queue")}</h2>
          {queue.length > 0 && (
            <p className="text-xs truncate text-[var(--text-muted)]">
              {t("media.music.trackCount", { count: queue.length })}
              {total > 0 ? ` · ${formatDurationSec(total)}` : ""}
            </p>
          )}
        </div>
        {queue.length > 0 && (
          <button {...lock} type="button" onClick={() => setNaming((v) => !v)} disabled={!!lock.disabled || saving} aria-expanded={naming} className={pill}>
            <Save size={ICON.sm} aria-hidden="true" />
            {t("common.save")}
          </button>
        )}
        {queue.length > (playing ? 1 : 0) && (
          <button type="button" onClick={clearQueue} aria-label={t("media.syncplay.clearQueue")} className={pill}>
            {t("common.clear")}
          </button>
        )}
      </div>

      {naming && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
          className="flex items-center gap-2 mx-3 mb-2 pl-3 pr-1.5 py-1.5 rounded-[var(--radius-md)] bg-[var(--surface)] focus-within:outline focus-within:outline-2 focus-within:outline-[var(--accent)]"
        >
          <input
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={t("media.music.createPlaylistPrompt")}
            aria-label={t("media.music.createPlaylistPrompt")}
            style={{ outline: "none" }}
            className="flex-1 min-w-0 bg-transparent border-none outline-none focus-visible:outline-none text-base text-[var(--text)] placeholder:text-[var(--text-muted)]"
          />
          <button
            type="submit"
            disabled={!wanted || saving}
            className="shrink-0 min-h-10 px-3.5 rounded-full text-sm font-semibold border-none cursor-pointer bg-[var(--accent)] text-[var(--filter-active-text)] disabled:opacity-50 disabled:cursor-default"
          >
            {t("media.music.saveQueueAsPlaylist")}
          </button>
        </form>
      )}

      {queue.length === 0 ? (
        <div className="flex-1 flex flex-col items-center justify-center gap-3 px-9 text-center">
          <span className="w-24 h-24 rounded-full flex items-center justify-center bg-[var(--surface)] text-[var(--text-muted)]">
            <ListMusic size={40} aria-hidden="true" />
          </span>
          <p className="text-lg font-bold text-[var(--text)]">{t("media.music.queueEmptyTitle")}</p>
          <p className="text-sm text-[var(--text-muted)]">{t("media.music.queueEmptyHint")}</p>
        </div>
      ) : (
        <>
          <p className="px-4 pt-2 pb-1 text-xs text-[var(--text-muted)]">{t("media.music.queueTouchHint")}</p>
          <QueueList zoneId="queue-sheet" roomy className="flex-1 min-h-0 overflow-y-auto px-1 pb-4" />
          {!playing && (
            <div className="px-3 pt-2 pb-[calc(0.75rem+env(safe-area-inset-bottom))] border-t border-[var(--border)] bg-[var(--surface)]">
              <button
                type="button"
                onClick={() => play(queue[0], queue, null)}
                className="w-full min-h-12 inline-flex items-center justify-center gap-2 rounded-full text-base font-semibold border-none cursor-pointer bg-[var(--accent)] text-[var(--filter-active-text)]"
              >
                <Play size={ICON.md} aria-hidden="true" />
                {t("media.music.playQueue")}
              </button>
            </div>
          )}
        </>
      )}
    </div>
  );
}
