import { useCallback, useRef } from "react";
import { useTranslation } from "react-i18next";
import { eveyFetch, formatBytes } from "@evey/api";
import type { TrashOptions } from "@evey/client";
import { Modal } from "@/components/ui/Modal";
import { Button } from "@/components/ui/Button";
import { ConfirmPath } from "./ConfirmPath";
import { CANCEL_CLASS, useHostConfirm, type AskingPlugin } from "./useHostConfirm";

// The host's answer to evey.media.trash: Evey's own confirmation, built from
// the server's record of each item (title, path, size, quality), never from
// what the plugin sent. Nothing moves until the administrator says yes here,
// and the move runs on the administrator's own session. A whole list costs
// two requests, the preview and the move, whatever its length. The reason a
// plugin gives is only recorded with the trashed files: it is the plugin's
// word, so the dialog does not show it.

const PREVIEW_URL = "/api/v1/admin/media/trash/preview";
const TRASH_URL = "/api/v1/admin/media/trash";
const RESTORE_URL = "/api/v1/admin/media/trash/restore-batch";

/** Why an item cannot go to the trash; "ok" when it can. */
type TrashState = "ok" | "not_found" | "no_file" | "outside_library";

/** One item as the server describes it. 64-bit numbers arrive as strings. */
export interface TrashCandidate {
  id: string;
  state: TrashState;
  title?: string;
  year?: number;
  filePath?: string;
  fileSize?: string | number;
  height?: number;
  videoCodec?: string;
  hdr?: string;
  bitrate?: string | number;
  audioCodec?: string;
  channels?: number;
}

export interface TrashResult {
  /** pending: the file is being copied to another disk in the background. */
  trashed: { id: string; trashedPath: string; pending: boolean }[];
  failed: { id: string; message: string }[];
}

// What the plugin reads for an item the dialog showed as not movable: the
// server's own words for the same refusal.
const REFUSALS: Record<Exclude<TrashState, "ok">, string> = {
  not_found: "media item not found",
  no_file: "media item has no file of its own",
  outside_library: "media file is outside its library's folders",
};

/** "2160p HEVC HDR · 25.0 Mb/s · EAC3 5.1", from the fields the server worked out. */
export function qualityLine(item: TrashCandidate): string {
  const parts: string[] = [];
  const video = [item.height ? `${item.height}p` : "", (item.videoCodec ?? "").toUpperCase(), item.hdr ?? ""].filter(Boolean).join(" ");
  if (video) parts.push(video);
  const bps = Number(item.bitrate) || 0;
  if (bps > 0) parts.push(`${(bps / 1e6).toFixed(1)} Mb/s`);
  if (item.audioCodec) {
    const n = item.channels ?? 0;
    const ch = n ? (n >= 6 ? `${n - 1}.1` : `${n}.0`) : "";
    parts.push([item.audioCodec.toUpperCase(), ch].filter(Boolean).join(" "));
  }
  return parts.join(" · ");
}

async function loadCandidates(ids: string[]): Promise<TrashCandidate[]> {
  const res = await eveyFetch<{ items?: (Omit<TrashCandidate, "state"> & { state?: string })[] }>({ url: PREVIEW_URL, method: "POST", data: { ids } });
  const items = (res.items ?? []).map((i): TrashCandidate => ({
    ...i,
    // A state this client does not know is not a yes.
    state: i.state === "ok" || i.state === "no_file" || i.state === "outside_library" ? i.state : "not_found",
  }));
  if (!items.some((i) => i.state === "ok")) throw new Error("none of these items can be moved to the trash");
  return items;
}

// What the server records with the trashed files: the reason, and the kept
// copy of each item that really goes. Absent ones are left out of the body.
function recorded(ids: string[], options: TrashOptions): { reason?: string; kept?: { id: string; keptId: string }[] } {
  const kept = ids.flatMap((id) => (options.kept?.[id] ? [{ id, keptId: options.kept[id] }] : []));
  return { ...(options.reason ? { reason: options.reason } : {}), ...(kept.length > 0 ? { kept } : {}) };
}

// One call for exactly the items the dialog showed as movable; the others
// come back failed with the reason it gave.
async function trashAll(candidates: TrashCandidate[], options: TrashOptions = {}): Promise<TrashResult> {
  const result: TrashResult = { trashed: [], failed: [] };
  for (const c of candidates) if (c.state !== "ok") result.failed.push({ id: c.id, message: REFUSALS[c.state] });
  const ids = candidates.filter((c) => c.state === "ok").map((c) => c.id);
  try {
    const res = await eveyFetch<{
      trashed?: { id?: string; trashedPath?: string; pending?: boolean }[];
      failed?: { id?: string; message?: string }[];
    }>({ url: TRASH_URL, method: "POST", data: { ids, ...recorded(ids, options) } });
    for (const t of res.trashed ?? []) result.trashed.push({ id: t.id ?? "", trashedPath: t.trashedPath ?? "", pending: !!t.pending });
    for (const f of res.failed ?? []) result.failed.push({ id: f.id ?? "", message: f.message ?? "" });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    for (const id of ids) result.failed.push({ id, message });
  }
  return result;
}

export interface RestoreResult {
  restored: { trashedPath: string; restoredPath: string }[];
  failed: { trashedPath: string; message: string }[];
}

/**
 * Undoes a trash: the files go back where they were in one call, on the
 * administrator's session. Nothing is destroyed by it, so no confirmation;
 * the server only ever moves a file OUT of a library trash.
 */
export async function restoreTrashed(paths: string[]): Promise<RestoreResult> {
  const result: RestoreResult = { restored: [], failed: [] };
  try {
    const res = await eveyFetch<{
      restored?: { trashedPath?: string; restoredPath?: string }[];
      failed?: { trashedPath?: string; message?: string }[];
    }>({ url: RESTORE_URL, method: "POST", data: { trashedPaths: paths } });
    for (const r of res.restored ?? []) result.restored.push({ trashedPath: r.trashedPath ?? "", restoredPath: r.restoredPath ?? "" });
    for (const f of res.failed ?? []) result.failed.push({ trashedPath: f.trashedPath ?? "", message: f.message ?? "" });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    for (const p of paths) result.failed.push({ trashedPath: p, message });
  }
  return result;
}

export function useTrashConfirm(plugin: AskingPlugin) {
  const { t, i18n } = useTranslation();
  const { data: candidates, busy, armed, open, cancel, run } = useHostConfirm<TrashCandidate[], TrashResult>(plugin.id);

  // The options of the call whose dialog is open. Set once the single
  // confirmation is taken, so a call refused meanwhile cannot replace them.
  const asked = useRef<TrashOptions>({});

  const request = useCallback((ids: string[], options: TrashOptions = {}) => open(async () => {
    const loaded = await loadCandidates(ids);
    asked.current = options;
    return loaded;
  }), [open]);

  const movable = (candidates ?? []).filter((c) => c.state === "ok");
  const count = movable.length;
  const totalSize = movable.reduce((sum, c) => sum + (Number(c.fileSize) || 0), 0);

  const dialog = (
    <Modal open={candidates !== null} onClose={cancel} title={t("admin.plugins.trash.title", { count })} size="lg">
      <p className="text-sm text-[var(--text-muted)] mb-3">{t("admin.plugins.trash.explain", { plugin: plugin.name })}</p>
      <p className="text-sm font-medium text-[var(--text)] mb-2" data-testid="trash-confirm-summary">
        {t("admin.plugins.trash.summary", { count, size: formatBytes(totalSize, i18n.language) })}
      </p>
      <ul className="flex flex-col gap-2 mb-4 max-h-[50vh] overflow-y-auto" data-testid="trash-confirm-list">
        {(candidates ?? []).map((c) => (
          <li key={c.id} data-state={c.state} className={`rounded-[var(--radius-md)] border border-[var(--border)] px-3 py-2 ${c.state === "ok" ? "" : "opacity-50"}`}>
            <div className="text-sm font-medium">
              {c.title || c.id}
              {c.year ? ` (${c.year})` : ""}
              {Number(c.fileSize) > 0 ? ` - ${formatBytes(c.fileSize ?? 0, i18n.language)}` : ""}
            </div>
            {c.state === "ok" ? (
              <div className="text-xs text-[var(--text-muted)]">{qualityLine(c)}</div>
            ) : (
              <div className="text-xs text-[var(--text-muted)]">{t(`admin.plugins.trash.state.${c.state}`)}</div>
            )}
            <ConfirmPath path={c.filePath} className="text-[var(--text-muted)]" />
          </li>
        ))}
      </ul>
      <div className="flex justify-end gap-2">
        <Button variant="ghost" className={CANCEL_CLASS} onClick={cancel} disabled={busy}>{t("common.cancel")}</Button>
        <Button variant="danger" onClick={() => candidates && void run((shown) => trashAll(shown, asked.current), candidates)} disabled={busy || !armed} data-testid="trash-confirm-btn">
          {t("admin.plugins.trash.confirm", { count })}
        </Button>
      </div>
    </Modal>
  );

  return { request, dialog };
}
