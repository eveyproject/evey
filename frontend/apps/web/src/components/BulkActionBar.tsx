import type { ReactNode } from "react";
import { CheckCheck, Eye, EyeOff, FolderPlus, Heart, ListPlus, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useAuthStore } from "@evey/store";
import { Button } from "@/components/ui/Button";
import { useDemoLock } from "@/hooks/useDemoMode";

export interface BulkActionBarProps {
  count: number;
  onClear: () => void;
  onMarkWatched: () => void;
  onMarkUnwatched: () => void;
  onAddToPlaylist: () => void;
  onAddToCollection: () => void;
  markWatchedPending?: boolean;
  markUnwatchedPending?: boolean;
  /** Selection mode is on: a phone keeps the bar up before anything is picked. */
  active?: boolean;
  /** Shown on a phone only, where the page has no selection bar of its own. */
  onSelectAll?: () => void;
  onAddToFavorites?: () => void;
  addToFavoritesPending?: boolean;
}

const PHONE_ICON_BUTTON = "phone:w-10 phone:h-10 phone:p-0 phone:shrink-0";

/** The label, reduced to its icon on a phone so every action fits one line. */
function ActionLabel({ icon, children }: { icon: ReactNode; children: ReactNode }) {
  return (
    <>
      <span className="hidden phone:block" aria-hidden="true">{icon}</span>
      <span className="phone:hidden">{children}</span>
    </>
  );
}

export function BulkActionBar({
  count,
  onClear,
  onMarkWatched,
  onMarkUnwatched,
  onAddToPlaylist,
  onAddToCollection,
  markWatchedPending,
  markUnwatchedPending,
  active = false,
  onSelectAll,
  onAddToFavorites,
  addToFavoritesPending,
}: BulkActionBarProps) {
  const { t } = useTranslation();
  const { lock } = useDemoLock();
  // AddCollectionItem is RoleAdmin server-side. The decision lives here rather
  // than at each call site so the library and the favorites bar can never
  // disagree about it.
  const isAdmin = useAuthStore((s) => s.isAdmin);
  const label = {
    watched: t("media.library.markWatched", "Mark watched"),
    unwatched: t("media.library.markUnwatched", "Mark unwatched"),
    favorites: t("media.library.addToFavorites"),
    playlist: t("media.library.addToPlaylist", "Add to playlist"),
    collection: t("media.library.addToCollection", "Add to collection"),
    all: t("common.selectAll"),
  };
  const idle = count === 0;
  return (
    <div
      className={`fixed bottom-0 left-0 right-0 z-overlay flex items-center gap-2 px-4 py-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] flex-wrap phone:flex-nowrap phone:gap-1 phone:px-2 phone:py-2 phone:overflow-x-auto shadow-2xl bg-[var(--surface)] border-t border-[var(--accent)] transition-transform duration-250 ease-out ${count > 0 ? "translate-y-0" : active ? "translate-y-full phone:translate-y-0" : "translate-y-full"}`}
      aria-live="polite"
    >
      <span
        className="text-sm font-semibold px-2 py-0.5 rounded-full phone:mr-auto bg-[var(--accent)] text-[var(--filter-active-text)]"
      >
        {count}
      </span>
      <span className="text-sm mr-1 phone:hidden text-[var(--text-muted)]">{t("media.library.selected", "selected")}</span>

      {onSelectAll && (
        <div className="hidden phone:contents">
          <Button variant="secondary" onClick={onSelectAll} aria-label={label.all} title={label.all} className={PHONE_ICON_BUTTON} data-testid="bulk-select-all">
            <CheckCheck size={20} aria-hidden="true" />
          </Button>
        </div>
      )}
      <Button {...lock} variant="secondary" onClick={onMarkWatched} loading={markWatchedPending} disabled={!!lock.disabled || idle} aria-label={label.watched} className={PHONE_ICON_BUTTON}>
        <ActionLabel icon={<Eye size={20} />}>{label.watched}</ActionLabel>
      </Button>
      <Button {...lock} variant="secondary" onClick={onMarkUnwatched} loading={markUnwatchedPending} disabled={!!lock.disabled || idle} aria-label={label.unwatched} className={PHONE_ICON_BUTTON}>
        <ActionLabel icon={<EyeOff size={20} />}>{label.unwatched}</ActionLabel>
      </Button>
      {onAddToFavorites && (
        <div className="hidden phone:contents">
          <Button {...lock} variant="secondary" onClick={onAddToFavorites} loading={addToFavoritesPending} disabled={!!lock.disabled || idle} aria-label={label.favorites} className={PHONE_ICON_BUTTON} data-testid="bulk-add-to-favorites">
            <Heart size={20} aria-hidden="true" />
          </Button>
        </div>
      )}
      <Button {...lock} variant="secondary" onClick={onAddToPlaylist} disabled={!!lock.disabled || idle} aria-label={label.playlist} className={PHONE_ICON_BUTTON}>
        <ActionLabel icon={<ListPlus size={20} />}>{label.playlist}</ActionLabel>
      </Button>
      {isAdmin && (
        <Button {...lock} variant="secondary" onClick={onAddToCollection} disabled={!!lock.disabled || idle} aria-label={label.collection} className={PHONE_ICON_BUTTON} data-testid="bulk-add-to-collection">
          <ActionLabel icon={<FolderPlus size={20} />}>{label.collection}</ActionLabel>
        </Button>
      )}

      <button
        type="button"
        onClick={onClear}
        className="ml-auto flex items-center justify-center w-7 h-7 phone:order-first phone:ml-0 phone:w-10 phone:h-10 phone:shrink-0 rounded-full transition-colors-fast hover:bg-[var(--surface-raised)] text-[var(--text-muted)]"
        aria-label={t("common.clearSelection")}
      >
        <X size={16} />
      </button>
    </div>
  );
}
