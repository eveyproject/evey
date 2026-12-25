import { Check } from "lucide-react";
import { List } from "lucide-react";
import { useTranslation } from "react-i18next";
import { PHONE_SHEET, PHONE_TAP, keepTouch } from "./playerPhone";
import { seasonLabel, type V1MediaItem } from "@evey/api";
import { Select } from "@/components/ui/Select";

export interface EpisodeNavItem { id: string; title?: string; indexNumber?: number; seasonIndexNumber?: number; type?: V1MediaItem["type"]; seriesTitle?: string }
export interface SeasonNavItem { id: string; title?: string; indexNumber?: number }

export interface EpisodesPanelProps {
  seasons: SeasonNavItem[];
  currentSeasonId: string;
  episodes: EpisodeNavItem[];
  currentEpisodeId: string;
  onSeasonChange: (id: string) => void;
  onEpisodeChange: (id: string) => void;
  open: boolean;
  onToggle: () => void;
}

export function EpisodesPanel({ seasons, currentSeasonId, episodes, currentEpisodeId, onSeasonChange, onEpisodeChange, open, onToggle }: EpisodesPanelProps) {
  const { t } = useTranslation();
  function toggle(e: React.MouseEvent) {
    e.stopPropagation();
    onToggle();
  }

  return (
    <div className="relative">
      <button onClick={toggle} aria-label={t("player.controls.episodes")} aria-expanded={open} aria-haspopup="true" title={t("player.controls.episodes")} className={`${PHONE_TAP} text-white hover:text-[var(--accent)] transition-colors-fast p-1`}>
        <List size={20}  aria-hidden="true" />
      </button>
      {open && (
        <div
          className={`absolute bottom-full mb-2 right-0 w-72 rounded-[var(--radius-md)] shadow-xl overflow-hidden z-badge bg-[var(--surface)] border border-[var(--border)] ${PHONE_SHEET} phone:flex phone:flex-col`}
          onClick={(e) => e.stopPropagation()}
          onTouchStart={keepTouch}
        >
          {seasons.length > 1 && (
            <div className="phone:shrink-0 px-3 py-2 border-b border-[var(--border)]">
              <Select
                value={currentSeasonId}
                onChange={onSeasonChange}
                options={seasons.map((s) => ({
                  value: s.id,
                  label: seasonLabel(s, t),
                }))}
              />
            </div>
          )}
          <div className="max-h-72 overflow-y-auto phone:max-h-none phone:min-h-0">
            {episodes.map((ep) => (
              <button
                key={ep.id}
                onClick={() => { onEpisodeChange(ep.id); onToggle(); }}
                aria-current={ep.id === currentEpisodeId || undefined}
                className={`flex items-center gap-2 w-full px-4 py-2 phone:py-2.5 text-sm hover:bg-[var(--surface-raised)] transition-colors-fast text-left ${ep.id === currentEpisodeId ? "text-[var(--accent)]" : "text-[var(--text)]"}`}
              >
                <span className="w-8 flex-shrink-0 font-mono text-xs text-[var(--text-muted)]">
                  E{ep.indexNumber ?? "?"}
                </span>
                <span className="flex-1 truncate">{ep.title}</span>
                {ep.id === currentEpisodeId && (
                  <Check size={12} className="flex-shrink-0" aria-hidden="true" />
                )}
              </button>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
