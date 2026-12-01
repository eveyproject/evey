import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { ArrowRight } from "lucide-react";
import { eveyFetch, formatBytes } from "@evey/api";
import { toast } from "@evey/store";
import type { MergeOutcome, MergeSeriesTarget, MergeSkipState } from "@evey/client";
import { Modal } from "@/components/ui/Modal";
import { Button } from "@/components/ui/Button";
import { Callout } from "@/components/ui/Callout";
import { ConfirmPath } from "./ConfirmPath";
import { CANCEL_CLASS, useHostConfirm, type AskingPlugin } from "./useHostConfirm";

// The host's answer to evey.media.mergeSeries. The plugin only names two
// series entries by their id: the dialog is built from the server's own
// preview of both (title, year, folder) and of every episode file (where it
// goes, or why it stays), and on yes the merge runs on the administrator's
// own session. Files move, none is deleted, so the dialog warns without the
// danger note of a purge. When the catalog lists a file the disk no longer
// has, the dialog also offers a scan of the library: a safe action, which
// answers the plugin without merging.

const PREVIEW_URL = "/api/v1/admin/media/series/merge/preview";
const MERGE_URL = "/api/v1/admin/media/series/merge";

/**
 * A scan answers when it ends, which can take minutes: the dialog only waits
 * this long for a refusal, then lets it run. Tests shorten it.
 */
export const mergeScan = { graceMs: 1500 };

// The request the libraries page sends to scan one library.
function scanLibrary(libraryId: string): Promise<unknown> {
  return eveyFetch<unknown>({ url: `/api/v1/libraries/${encodeURIComponent(libraryId)}/scan`, method: "POST" });
}

/** Rows drawn in the dialog; the summary still counts everything. */
const MAX_ROWS = 500;

/** Why the two entries cannot be merged at all. */
type RefusedState = "not_found" | "not_series" | "same_entry" | "different_library" | "different_series" | "no_folder" | "unknown";
type MoveState = "ok" | MergeSkipState | "unknown";

const REFUSED_STATES: RefusedState[] = ["not_found", "not_series", "same_entry", "different_library", "different_series", "no_folder"];
const SKIP_STATES: MergeSkipState[] = ["conflict_episode", "conflict_path", "no_file", "outside_library", "unreadable_name", "missing_file"];

interface WireSide {
  id?: string;
  title?: string;
  year?: number;
  folder?: string;
  episodes?: number;
}

/** One episode as the server sends it. 64-bit numbers arrive as strings. */
interface WireMove {
  episodeId?: string;
  season?: number;
  episode?: number;
  fromPath?: string;
  toPath?: string;
  size?: string | number;
  companions?: number;
  state?: string;
}

interface Side {
  title: string;
  year: number;
  folder: string;
  episodes: number;
}

interface Move {
  episodeId: string;
  season: number;
  episode: number;
  fromPath: string;
  toPath: string;
  size: number;
  companions: number;
  /** What the dialog says of it; a state this client does not know is not a yes. */
  state: MoveState;
  /** The server's own word, handed to the plugin as it is. */
  rawState: string;
}

interface Preview {
  ids: MergeSeriesTarget;
  state: "ok" | RefusedState;
  rawState: string;
  /** The library both entries are in; empty from a server that does not say. */
  libraryId: string;
  source: Side;
  target: Side;
  moves: Move[];
}

function side(s: WireSide | undefined): Side {
  return { title: s?.title ?? "", year: Number(s?.year) || 0, folder: s?.folder ?? "", episodes: Number(s?.episodes) || 0 };
}

async function loadPreview(ids: MergeSeriesTarget): Promise<Preview> {
  const res = await eveyFetch<{ state?: string; libraryId?: string; source?: WireSide; target?: WireSide; moves?: WireMove[] }>({
    url: PREVIEW_URL,
    method: "POST",
    data: { sourceId: ids.from, targetId: ids.into },
  });
  const rawState = res.state ?? "";
  const state = rawState === "ok" ? "ok" : (REFUSED_STATES.find((s) => s === rawState) ?? "unknown");
  return {
    ids,
    state,
    rawState,
    libraryId: res.libraryId ?? "",
    source: side(res.source),
    target: side(res.target),
    // Nothing moves between two entries that cannot be merged, whatever came with the refusal.
    moves: state !== "ok" ? [] : (res.moves ?? []).map((m) => ({
      episodeId: m.episodeId ?? "",
      season: Number(m.season) || 0,
      episode: Number(m.episode) || 0,
      fromPath: m.fromPath ?? "",
      toPath: m.toPath ?? "",
      size: Number(m.size) || 0,
      companions: Number(m.companions) || 0,
      state: m.state === "ok" ? "ok" : (SKIP_STATES.find((s) => s === m.state) ?? "unknown"),
      rawState: m.state ?? "",
    })),
  };
}

// What the dialog already said stays behind, as the plugin reads it.
function leftBehind(preview: Preview): MergeOutcome["skipped"] {
  return preview.moves.flatMap((m) =>
    m.state === "ok" ? [] : [{ episodeId: m.episodeId, season: m.season, episode: m.episode, fromPath: m.fromPath, state: m.rawState }],
  );
}

// The server works the moves out again when it merges: its answer, not the
// preview, says what moved and what stayed.
async function mergeSeries(ids: MergeSeriesTarget): Promise<MergeOutcome> {
  const res = await eveyFetch<{
    moved?: WireMove[];
    skipped?: WireMove[];
    failed?: { episodeId?: string; fromPath?: string; message?: string }[];
    sourceRemoved?: boolean;
  }>({ url: MERGE_URL, method: "POST", data: { sourceId: ids.from, targetId: ids.into } });
  const at = (m: WireMove) => ({ episodeId: m.episodeId ?? "", season: Number(m.season) || 0, episode: Number(m.episode) || 0, fromPath: m.fromPath ?? "" });
  return {
    moved: (res.moved ?? []).map((m) => ({ ...at(m), toPath: m.toPath ?? "" })),
    skipped: (res.skipped ?? []).map((m) => ({ ...at(m), state: m.state ?? "" })),
    failed: (res.failed ?? []).map((f) => ({ episodeId: f.episodeId ?? "", fromPath: f.fromPath ?? "", message: f.message ?? "" })),
    sourceRemoved: !!res.sourceRemoved,
  };
}

function episodeLabel(m: Move): string {
  const two = (n: number) => String(n).padStart(2, "0");
  return `S${two(m.season)}E${two(m.episode)}`;
}

export function useMergeConfirm(plugin: AskingPlugin) {
  const { t, i18n } = useTranslation();
  const { data: preview, busy, armed, open, cancel, answer, refuse, run } = useHostConfirm<Preview, MergeOutcome>(plugin.id);
  // A merge call that failed: the dialog says so, and the plugin gets the
  // same message once the administrator has read it.
  const [failure, setFailure] = useState<string | null>(null);
  const acknowledge = useRef<(() => void) | null>(null);

  // The scan the dialog offers: being sent, or refused with this message.
  const [scanning, setScanning] = useState(false);
  const [scanFailure, setScanFailure] = useState<string | null>(null);
  const shown = useRef<Preview | null>(null);
  useEffect(() => {
    shown.current = preview;
    // A refused scan belongs to the dialog that showed it.
    if (preview === null) setScanFailure(null);
  }, [preview]);

  const request = useCallback((target: MergeSeriesTarget) => open(() => loadPreview(target)), [open]);

  const merge = useCallback(async (loaded: Preview): Promise<MergeOutcome> => {
    try {
      return await mergeSeries(loaded.ids);
    } catch (err) {
      setFailure(err instanceof Error ? err.message : String(err));
      await new Promise<void>((read) => { acknowledge.current = read; });
      acknowledge.current = null;
      setFailure(null);
      throw err;
    }
  }, []);

  // A page that leaves, or turns to another plugin, while the failure is
  // shown still answers the plugin.
  useEffect(() => () => acknowledge.current?.(), [plugin.id]);

  const moves = preview?.moves ?? [];
  const moving = moves.filter((m) => m.state === "ok");
  const staying = moves.filter((m) => m.state !== "ok");
  const count = moving.length;
  const totalSize = moving.reduce((sum, m) => sum + m.size, 0);
  const refused = preview !== null && preview.state !== "ok";
  const rows = [...moving, ...staying];
  const hidden = Math.max(0, rows.length - MAX_ROWS);
  // The catalog lists a file the disk no longer has: a scan brings it up to date.
  const stale = !refused && !!preview?.libraryId && staying.some((m) => m.state === "missing_file");
  // Every episode is on both sides: the administrator has to drop one copy first.
  const onlyConflicts = !refused && count === 0 && staying.length > 0 && staying.every((m) => m.state === "conflict_episode");

  // Starts the scan and answers the plugin without merging. Only a refusal
  // that comes at once keeps the dialog open; one that comes later is a toast.
  const scan = async () => {
    if (!preview || scanning || busy) return;
    const loaded = preview;
    const failedScan = (err: unknown) => t("admin.plugins.merge.scanFailed", { message: err instanceof Error ? err.message : String(err) });
    setScanning(true);
    setScanFailure(null);
    const call = scanLibrary(loaded.libraryId);
    const early = await Promise.race([
      call.then(() => null, (err: unknown) => ({ err })),
      new Promise<null>((r) => setTimeout(() => r(null), mergeScan.graceMs)),
    ]);
    setScanning(false);
    // The page left or turned to another plugin meanwhile: that dialog was answered.
    if (shown.current !== loaded) return;
    if (early) {
      setScanFailure(failedScan(early.err));
      return;
    }
    // A scan longer than the request's own time limit is still running.
    call.catch((err: { errorCode?: string }) => {
      if (err?.errorCode !== "request_timeout") toast.error(failedScan(err));
    });
    answer({ moved: [], skipped: leftBehind(loaded), failed: [], sourceRemoved: false, rescan: true });
  };

  // Only a dialog that offered a merge can be refused by the administrator.
  // One that could only explain answers the plugin with what it explained.
  const close = () => {
    if (failure !== null) acknowledge.current?.();
    else if (!preview || scanning) return;
    else if (refused) refuse(new Error(`media.mergeSeries refused: ${preview.rawState || "unknown"}`));
    else if (count === 0) answer({ moved: [], skipped: leftBehind(preview), failed: [], sourceRemoved: false });
    else cancel();
  };

  const title = refused ? t("admin.plugins.merge.titleRefused") : preview !== null && count === 0 ? t("admin.plugins.merge.titleNothing") : t("admin.plugins.merge.title");
  // An entry the server no longer knows comes back blank: no card for it.
  const sides = (preview ? [{ role: "from", ...preview.source }, { role: "into", ...preview.target }] : []).filter((s) => s.title || s.folder);

  const dialog = (
    <Modal open={preview !== null} onClose={close} title={title} size="xl">
      <p className="text-sm text-[var(--text-muted)] mb-3" data-testid="merge-confirm-explain">{t("admin.plugins.merge.explain", { plugin: plugin.name })}</p>
      {refused && (
        <Callout className="mb-3" data-testid="merge-confirm-refused">{t(`admin.plugins.merge.refused.${preview.state}`)}</Callout>
      )}
      <div className="grid gap-2 sm:grid-cols-2 mb-3 empty:hidden">
        {sides.map((s) => (
          <div key={s.role} className="rounded-[var(--radius-md)] border border-[var(--border)] px-3 py-2" data-testid={`merge-confirm-${s.role}`}>
            <div className="text-xs text-[var(--text-muted)]">{t(`admin.plugins.merge.${s.role}`)}</div>
            <div className="text-sm font-medium">
              {s.title}
              {s.year ? ` (${s.year})` : ""}
            </div>
            <div className="text-xs text-[var(--text-muted)]">{t("admin.plugins.merge.episodes", { count: s.episodes })}</div>
            <ConfirmPath path={s.folder} className="text-[var(--text-muted)]" />
          </div>
        ))}
      </div>
      {!refused && count > 0 && (
        <>
          <Callout className="mb-3" data-testid="merge-confirm-warning">{t("admin.plugins.merge.warning")}</Callout>
          <p className="text-sm font-medium text-[var(--text)] mb-2" data-testid="merge-confirm-summary">
            {t("admin.plugins.merge.summary", { count, size: formatBytes(totalSize, i18n.language) })}
            {staying.length > 0 ? ` ${t("admin.plugins.merge.stays", { count: staying.length })}` : ""}
          </p>
        </>
      )}
      {!refused && preview !== null && count === 0 && (
        <p className="text-sm font-medium text-[var(--text)] mb-2" data-testid="merge-confirm-nothing">{t("admin.plugins.merge.nothing")}</p>
      )}
      {onlyConflicts && (
        <p className="text-sm text-[var(--text-muted)] mb-2" data-testid="merge-confirm-conflict-hint">{t("admin.plugins.merge.conflictHint")}</p>
      )}
      {stale && failure === null && (
        <Callout variant="info" className="mb-3" data-testid="merge-confirm-stale">{t("admin.plugins.merge.staleCatalog")}</Callout>
      )}
      {rows.length > 0 && (
        <ul className="flex flex-col gap-2 mb-4 max-h-[40vh] overflow-y-auto" data-testid="merge-confirm-list">
          {rows.slice(0, MAX_ROWS).map((m, i) => (
            // The index completes the key: an episode id is the server's, and may repeat.
            <li key={`${m.episodeId}-${i}`} data-state={m.state} className={`rounded-[var(--radius-md)] border border-[var(--border)] px-3 py-2 ${m.state === "ok" ? "" : "opacity-50"}`}>
              <div className="text-sm font-medium">
                {episodeLabel(m)}
                {m.size > 0 ? ` - ${formatBytes(m.size, i18n.language)}` : ""}
                {m.state === "ok" && m.companions > 0 ? ` - ${t("admin.plugins.merge.companions", { count: m.companions })}` : ""}
              </div>
              {m.state !== "ok" && <div className="text-xs text-[var(--text-muted)]">{t(`admin.plugins.merge.state.${m.state}`)}</div>}
              <ConfirmPath path={m.fromPath} className="text-[var(--text-muted)]" />
              {m.state === "ok" && (
                <div className="flex items-start gap-1">
                  <ArrowRight size={12} className="mt-0.5 shrink-0 text-[var(--text-muted)]" aria-hidden="true" />
                  <span className="sr-only">{t("admin.plugins.merge.movesTo")}</span>
                  <ConfirmPath path={m.toPath} className="text-[var(--text)]" />
                </div>
              )}
            </li>
          ))}
          {hidden > 0 && (
            <li className="text-xs text-[var(--text-muted)] px-3 py-1" data-testid="merge-confirm-more">
              {t("admin.plugins.merge.more", { count: hidden })}
            </li>
          )}
        </ul>
      )}
      {failure !== null && (
        <Callout variant="danger" live className="mb-3" data-testid="merge-confirm-failed">{t("admin.plugins.merge.failed", { message: failure })}</Callout>
      )}
      {scanFailure !== null && failure === null && (
        <Callout variant="danger" live className="mb-3" data-testid="merge-confirm-scan-failed">{scanFailure}</Callout>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        {failure !== null || refused || count === 0 ? (
          <Button variant="ghost" className={CANCEL_CLASS} onClick={close} disabled={scanning}>{t("common.close")}</Button>
        ) : (
          <Button variant="ghost" className={CANCEL_CLASS} onClick={close} disabled={busy || scanning}>{t("common.cancel")}</Button>
        )}
        {/* A safe action: no arming delay, and never drawn as the danger. */}
        {stale && failure === null && (
          <Button variant="secondary" onClick={() => void scan()} disabled={busy || scanning} data-testid="merge-confirm-scan-btn">{t("admin.plugins.merge.scan")}</Button>
        )}
        {failure === null && !refused && count > 0 && (
          <>
            <Button variant="danger" onClick={() => preview && void run(merge, preview)} disabled={busy || scanning || !armed} data-testid="merge-confirm-btn">
              {t("admin.plugins.merge.confirm", { count })}
            </Button>
          </>
        )}
      </div>
    </Modal>
  );

  return { request, dialog };
}
