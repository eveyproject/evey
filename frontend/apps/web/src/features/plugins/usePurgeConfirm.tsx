import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { eveyFetch, eveyFetchRaw, formatBytes } from "@evey/api";
import type { PurgeOutcome, PurgeTarget, TrashedItem, TrashedList } from "@evey/client";
import { Modal } from "@/components/ui/Modal";
import { Button } from "@/components/ui/Button";
import { Callout } from "@/components/ui/Callout";
import { ConfirmPath } from "./ConfirmPath";
import { CANCEL_CLASS, useHostConfirm, type AskingPlugin } from "./useHostConfirm";

// The host's answers to evey.media.trashed and evey.media.purge. Emptying
// deletes from the disk for good, so the confirmation is built from the
// server's own list of the trash, read when the plugin asks, never from what
// the plugin sent; and what the dialog counted is exactly what is posted. A
// long list draws its first rows and says how many more there are: the
// title, the total and the button always count them all.

interface WireItem {
  trashedPath?: string;
  originalPath?: string;
  libraryId?: string;
  libraryName?: string;
  size?: string | number;
  companions?: number;
  companionsSize?: string | number;
  trashedAt?: string;
  title?: string;
  year?: number;
  itemType?: string;
  seriesTitle?: string;
  season?: number;
  episode?: number;
  reason?: string;
  keptPath?: string;
  trashedBy?: string;
  pluginId?: string;
  hasPoster?: boolean;
  tmdbId?: number;
  imdbId?: string;
}

/** The server's purge takes this many paths a call; a larger trash goes in several. */
const PURGE_CHUNK = 500;
/** Rows drawn in the dialog; the header still counts everything. */
const MAX_ROWS = 500;

/** What the library trash folders hold, on the administrator's session. */
export async function listTrashed(): Promise<TrashedList> {
  const res = await eveyFetch<{ items?: WireItem[]; totalSize?: string | number }>({ url: "/api/v1/admin/media/trash", method: "GET" });
  return {
    items: (res.items ?? []).map((i) => ({
      trashedPath: i.trashedPath ?? "",
      originalPath: i.originalPath ?? "",
      libraryId: i.libraryId ?? "",
      libraryName: i.libraryName ?? "",
      size: Number(i.size) || 0,
      companions: Number(i.companions) || 0,
      companionsSize: Number(i.companionsSize) || 0,
      trashedAt: i.trashedAt ?? "",
      title: i.title ?? "",
      year: Number(i.year) || 0,
      itemType: i.itemType === "movie" || i.itemType === "episode" ? i.itemType : "",
      seriesTitle: i.seriesTitle ?? "",
      season: Number(i.season) || 0,
      episode: Number(i.episode) || 0,
      reason: i.reason ?? "",
      keptPath: i.keptPath ?? "",
      trashedBy: i.trashedBy ?? "",
      pluginId: i.pluginId ?? "",
      hasPoster: !!i.hasPoster,
      tmdbId: Number(i.tmdbId) || 0,
      imdbId: i.imdbId ?? "",
    })),
    totalSize: Number(res.totalSize) || 0,
  };
}

/**
 * The poster Evey kept of one trashed file, `width` pixels wide, on the
 * administrator's session. A file without one answers "no poster".
 */
export async function trashedPoster(trashedPath: string, width: number): Promise<Blob> {
  let res: Response;
  try {
    res = await eveyFetchRaw({ url: `/api/v1/admin/media/trash/poster?trashed_path=${encodeURIComponent(trashedPath)}&w=${width}`, method: "GET" });
  } catch (err) {
    if ((err as { httpStatus?: number })?.httpStatus === 404) throw new Error("no poster");
    throw err;
  }
  if (res.status === 404) throw new Error("no poster");
  if (!res.ok) throw new Error(`trashed poster unavailable: ${res.status}`);
  return res.blob();
}

// What the dialog is built from: the server's list, narrowed to what was asked.
async function loadPurge(target: PurgeTarget): Promise<TrashedItem[]> {
  let listed = (await listTrashed()).items;
  if (Array.isArray(target)) {
    const asked = new Set(target);
    listed = listed.filter((i) => asked.has(i.trashedPath));
    if (listed.length === 0) throw new Error("none of these files is in the trash");
  } else if (listed.length === 0) {
    throw new Error("the trash is empty");
  }
  return listed;
}

// Always the paths that were counted, never "all": a file trashed after the
// dialog opened was not confirmed.
async function purgeAll(items: TrashedItem[]): Promise<PurgeOutcome> {
  const result: PurgeOutcome = { purged: [], freedBytes: 0, failed: [] };
  for (let at = 0; at < items.length; at += PURGE_CHUNK) {
    const trashedPaths = items.slice(at, at + PURGE_CHUNK).map((i) => i.trashedPath);
    try {
      const res = await eveyFetch<{ purgedPaths?: string[]; freedBytes?: string | number; failed?: { trashedPath?: string; message?: string }[] }>({
        url: "/api/v1/admin/media/trash/purge",
        method: "POST",
        data: { trashedPaths },
      });
      result.purged.push(...(res.purgedPaths ?? []));
      result.freedBytes += Number(res.freedBytes) || 0;
      for (const f of res.failed ?? []) result.failed.push({ trashedPath: f.trashedPath ?? "", message: f.message ?? "" });
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      for (const p of trashedPaths) result.failed.push({ trashedPath: p, message });
    }
  }
  return result;
}

export function usePurgeConfirm(plugin: AskingPlugin) {
  const { t, i18n } = useTranslation();
  const { data: items, busy, armed, open, cancel, run } = useHostConfirm<TrashedItem[], PurgeOutcome>(plugin.id);

  const request = useCallback((target: PurgeTarget) => open(() => loadPurge(target)), [open]);

  const count = items?.length ?? 0;
  const totalSize = (items ?? []).reduce((sum, i) => sum + i.size + i.companionsSize, 0);
  const hidden = Math.max(0, count - MAX_ROWS);

  const dialog = (
    <Modal open={items !== null} onClose={cancel} title={t("admin.plugins.trash.purge.title", { count })} size="lg">
      <p className="text-sm text-[var(--text-muted)] mb-3" data-testid="purge-confirm-explain">{t("admin.plugins.trash.purge.explain", { plugin: plugin.name })}</p>
      <Callout variant="danger" className="mb-3" data-testid="purge-confirm-warning">{t("admin.plugins.trash.purge.warning")}</Callout>
      <p className="text-sm font-medium text-[var(--text)] mb-2" data-testid="purge-confirm-summary">
        {t("admin.plugins.trash.purge.summary", { count, size: formatBytes(totalSize, i18n.language) })}
      </p>
      <ul className="flex flex-col gap-2 mb-4 max-h-[50vh] overflow-y-auto" data-testid="purge-confirm-list">
        {(items ?? []).slice(0, MAX_ROWS).map((i) => (
          <li key={i.trashedPath} className="rounded-[var(--radius-md)] border border-[var(--border)] px-3 py-2">
            <ConfirmPath path={i.originalPath} className="text-[var(--text)]" />
            <div className="text-xs text-[var(--text-muted)]">
              {formatBytes(i.size + i.companionsSize, i18n.language)}
              {i.libraryName ? ` - ${i.libraryName}` : ""}
            </div>
          </li>
        ))}
        {hidden > 0 && (
          <li className="text-xs text-[var(--text-muted)] px-3 py-1" data-testid="purge-confirm-more">
            {t("admin.plugins.trash.purge.more", { count: hidden })}
          </li>
        )}
      </ul>
      <div className="flex justify-end gap-2">
        <Button variant="ghost" className={CANCEL_CLASS} onClick={cancel} disabled={busy}>{t("common.cancel")}</Button>
        <Button variant="danger" onClick={() => items && void run(purgeAll, items)} disabled={busy || !armed} data-testid="purge-confirm-btn">
          {t("admin.plugins.trash.purge.confirm", { count })}
        </Button>
      </div>
    </Modal>
  );

  return { request, dialog };
}
