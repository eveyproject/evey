import { useState } from "react";
import { ChevronRight } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { V1MediaItem } from "@evey/api";
import { Badge } from "@/components/ui/Badge";
import { StreamList } from "./StreamList";
import { MediaTechSummary } from "./MediaTechSummary";
import { episodeFileRows, formatBytes, formatDurationMs, isPositive, useLibraryServiceListMediaItems } from "@evey/api";
import { sortEpisodesByIndex } from "@evey/client";
import { SEASON_EPISODES_PAGE_SIZE } from "./MediaDetailSeries";

export function MediaDetailFileInfo({ item }: { item: V1MediaItem }) {
  const { t } = useTranslation();
  const [fileInfoOpen, setFileInfoOpen] = useState(false);
  const duration = formatDurationMs(item.durationMs);
  // Overall bitrate: use the stored value, but fall back to size×8/duration when
  // it's 0/absent - MKV containers (and the prober) often don't carry an overall
  // bitrate, which otherwise renders a useless "0 kbps".
  const bitrateKbps = (() => {
    const stored = item.bitrate ? Number(item.bitrate) : 0;
    if (stored > 0) return Math.round(stored / 1000);
    const size = Number(item.fileSize ?? 0);
    const durSec = Number(item.durationMs ?? 0) / 1000;
    return size > 0 && durSec > 0 ? Math.round((size * 8) / durSec / 1000) : 0;
  })();

  // A container (series/season) has no file of its own. The API emits proto
  // zero values (EmitUnpopulated), so fileSize/durationMs arrive as the STRING
  // "0" - which is truthy in JS, so a naive `!item.fileSize` check let the
  // disclosure render with a useless "0 B". Gate on REAL presence instead.
  const hasFile =
    !!item.filePath ||
    Number(item.fileSize ?? 0) > 0 ||
    !!item.containerFormat ||
    (item.streams?.length ?? 0) > 0;
  if (!hasFile) {
    // A series or a season owns no file, but an admin is told the folder its
    // episodes share: it is what tells two entries of the same show apart.
    if (!item.folderPath) return null;
    return (
      <div className="mt-10">
        <FileInfoToggle open={fileInfoOpen} onToggle={() => setFileInfoOpen((v) => !v)} label={t("media.detail.fileInfo")} />
        {fileInfoOpen && (
          <div className="space-y-2">
            <SourcePath label={t("media.detail.folderPath", "Folder")} path={item.folderPath} />
            {item.type === "MEDIA_ITEM_TYPE_SEASON" && item.id && (
              <SeasonEpisodeFiles seasonId={item.id} folderPath={item.folderPath} />
            )}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="mt-10">
      {/* The technical summary is always visible: it was the whole point of the
          disclosure for most viewers, and keeping it collapsed meant nobody knew
          what they were about to play. The exhaustive per-track list stays
          behind the toggle. */}
      <div className="mb-3">
        <MediaTechSummary item={item} />
      </div>
      <FileInfoToggle open={fileInfoOpen} onToggle={() => setFileInfoOpen((v) => !v)} label={t("media.detail.fileInfo")} />
      {fileInfoOpen && (
        <div className="space-y-2">
          {item.filePath && <SourcePath label={t("media.detail.filePath", "File")} path={item.filePath} />}
          <div className="flex gap-4 flex-wrap">
            {isPositive(item.fileSize) && <Badge variant="default">{formatBytes(item.fileSize)}</Badge>}
            {item.containerFormat && <Badge variant="default">{item.containerFormat.toUpperCase()}</Badge>}
            {bitrateKbps > 0 && <Badge variant="default">{bitrateKbps} kbps</Badge>}
            {duration && <Badge variant="default">{duration}</Badge>}
          </div>
          {item.streams && item.streams.length > 0 && (
            <div className="mt-4"><StreamList streams={item.streams} /></div>
          )}
        </div>
      )}
    </div>
  );
}

function FileInfoToggle({ open, onToggle, label }: { open: boolean; onToggle: () => void; label: string }) {
  return (
    <button
      className="flex items-center gap-2 text-sm font-semibold mb-3 text-[var(--text-muted)]"
      onClick={onToggle}
      aria-expanded={open}
      aria-label={label}
    >
      <ChevronRight
        className="transition-transform-fast"
        size={16}
        style={{ transform: open ? "rotate(90deg)" : "rotate(0deg)" }}
        aria-hidden="true" />
      {label}
    </button>
  );
}

/**
 * A path on the server, whole: it wraps instead of being cut, because the end
 * of it (the file name) is the part an admin reads, and it can be selected.
 */
export function SourcePath({ label, path }: { label: string; path: string }) {
  return (
    <div className="text-xs text-[var(--text-muted)]" data-testid="media-source-path">
      <span className="font-semibold">{label}</span>{" "}
      <span className="font-mono break-all select-all">{path}</span>
    </div>
  );
}

/**
 * Which file each episode of a season was given, one line per episode. It reads
 * the same list the episodes section shows (same query, so no second request).
 */
function SeasonEpisodeFiles({ seasonId, folderPath }: { seasonId: string; folderPath: string }) {
  const { data } = useLibraryServiceListMediaItems({ parentId: seasonId, "pagination.pageSize": SEASON_EPISODES_PAGE_SIZE });
  const rows = episodeFileRows(sortEpisodesByIndex(data?.items ?? []), folderPath);
  if (rows.length === 0) return null;
  return (
    <ul className="text-xs text-[var(--text-muted)] space-y-1" data-testid="season-episode-files">
      {rows.map((row) => (
        <li key={row.id} className="flex gap-3">
          <span className="font-semibold tabular-nums shrink-0 w-8">{row.code}</span>
          <span className="font-mono break-all select-all">{row.name}</span>
        </li>
      ))}
    </ul>
  );
}
