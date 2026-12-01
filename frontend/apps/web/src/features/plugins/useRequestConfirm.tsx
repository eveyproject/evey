import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { eveyFetch } from "@evey/api";
import type { RequestItem, RequestOutcome, RequestSkipReason } from "@evey/client";
import { Modal } from "@/components/ui/Modal";
import { Button } from "@/components/ui/Button";
import { Callout } from "@/components/ui/Callout";
import { RequestPoster } from "@/features/requests/RequestPoster";
import { CANCEL_CLASS, useHostConfirm, type AskingPlugin } from "./useHostConfirm";

// The host's answer to evey.media.request. The plugin only names films by
// their TMDB id: the dialog is built from the server's own resolution of each
// one (title, year, poster, and whether asking makes sense), and on yes the
// approved requests are created on the administrator's own session, in one
// call, for exactly the films that were shown as requestable.

const PREVIEW_URL = "/api/v1/admin/media-requests/missing/preview";
const CREATE_URL = "/api/v1/admin/media-requests/missing";

interface WireItem {
  mediaType?: string;
  tmdbId?: number;
}

interface PreviewRow {
  tmdbId: number;
  title: string;
  year: number;
  posterUrl: string;
  /** "ok", or why the film will be left out. */
  state: "ok" | RequestSkipReason;
}

interface Preview {
  rows: PreviewRow[];
  automations: number;
}

const SKIP_REASONS: RequestSkipReason[] = ["already_requested", "in_library", "unknown", "lookup_failed"];

// A state this client does not know is not a yes: the film is left out.
function skipReason(state: string | undefined): RequestSkipReason {
  return SKIP_REASONS.find((r) => r === state) ?? "unknown";
}

async function loadPreview(items: RequestItem[]): Promise<Preview> {
  const res = await eveyFetch<{
    items?: (WireItem & { title?: string; year?: number; posterUrl?: string; state?: string })[];
    matchingAutomations?: number;
  }>({ url: PREVIEW_URL, method: "POST", data: { items: items.map((i) => ({ mediaType: i.type, tmdbId: i.tmdbId })) } });
  return {
    rows: (res.items ?? []).map((i) => ({
      tmdbId: Number(i.tmdbId) || 0,
      title: i.title ?? "",
      year: Number(i.year) || 0,
      posterUrl: i.posterUrl ?? "",
      state: i.state === "ok" ? "ok" : skipReason(i.state),
    })),
    automations: Number(res.matchingAutomations) || 0,
  };
}

// What the dialog already said will not be requested, as the plugin reads it.
function leftOut(preview: Preview): RequestOutcome["skipped"] {
  return preview.rows.flatMap((r) => (r.state === "ok" ? [] : [{ type: "movie" as const, tmdbId: r.tmdbId, reason: r.state }]));
}

// One call, for exactly the films the dialog showed as requestable.
async function createRequests(preview: Preview): Promise<RequestOutcome> {
  const wanted = preview.rows.filter((r) => r.state === "ok");
  const outcome: RequestOutcome = { requested: [], skipped: leftOut(preview), failed: [], automations: preview.automations };
  try {
    const res = await eveyFetch<{
      requested?: (WireItem & { requestId?: string })[];
      skipped?: (WireItem & { reason?: string })[];
      failed?: (WireItem & { message?: string })[];
    }>({ url: CREATE_URL, method: "POST", data: { items: wanted.map((r) => ({ mediaType: "movie", tmdbId: r.tmdbId })) } });
    for (const r of res.requested ?? []) outcome.requested.push({ type: "movie", tmdbId: Number(r.tmdbId) || 0, requestId: r.requestId ?? "" });
    for (const s of res.skipped ?? []) outcome.skipped.push({ type: "movie", tmdbId: Number(s.tmdbId) || 0, reason: skipReason(s.reason) });
    for (const f of res.failed ?? []) outcome.failed.push({ type: "movie", tmdbId: Number(f.tmdbId) || 0, message: f.message ?? "" });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    for (const r of wanted) outcome.failed.push({ type: "movie", tmdbId: r.tmdbId, message });
  }
  return outcome;
}

export function useRequestConfirm(plugin: AskingPlugin) {
  const { t } = useTranslation();
  const { data: preview, busy, armed, open, cancel, answer, run } = useHostConfirm<Preview, RequestOutcome>(plugin.id);

  const request = useCallback((items: RequestItem[]) => open(() => loadPreview(items)), [open]);

  const rows = preview?.rows ?? [];
  const count = rows.filter((r) => r.state === "ok").length;

  // Closing a dialog that offered nothing to request is no refusal: the
  // plugin gets the reasons. Closing one that offered films is a no.
  const close = () => {
    if (preview && count === 0) answer({ requested: [], skipped: leftOut(preview), failed: [], automations: preview.automations });
    else cancel();
  };

  const dialog = (
    <Modal open={preview !== null} onClose={close} title={count === 0 ? t("admin.plugins.request.titleNone") : t("admin.plugins.request.title", { count })} size="lg">
      <p className="text-sm text-[var(--text-muted)] mb-3">{t("admin.plugins.request.explain", { plugin: plugin.name })}</p>
      {preview !== null && count > 0 && preview.automations === 0 && (
        <Callout className="mb-3" data-testid="request-confirm-no-automation">{t("admin.plugins.request.noAutomation")}</Callout>
      )}
      {preview !== null && count === 0 && (
        <p className="text-sm font-medium text-[var(--text)] mb-2" data-testid="request-confirm-nothing">{t("admin.plugins.request.nothing")}</p>
      )}
      <ul className="flex flex-col gap-2 mb-4 max-h-[50vh] overflow-y-auto" data-testid="request-confirm-list">
        {rows.map((r) => (
          <li
            key={r.tmdbId}
            data-state={r.state}
            className={`flex items-center gap-3 rounded-[var(--radius-md)] border border-[var(--border)] px-3 py-2 ${r.state === "ok" ? "" : "opacity-50"}`}
          >
            <div className="h-16 w-11 shrink-0 overflow-hidden rounded-[var(--radius-sm)]">
              <RequestPoster posterUrl={r.posterUrl} title={r.title} mediaType="movie" />
            </div>
            <div className="min-w-0">
              <div className="text-sm font-medium">
                {r.title || `TMDB ${r.tmdbId}`}
                {r.year ? ` (${r.year})` : ""}
              </div>
              {r.state !== "ok" && <div className="text-xs text-[var(--text-muted)]">{t(`admin.plugins.request.state.${r.state}`)}</div>}
            </div>
          </li>
        ))}
      </ul>
      <div className="flex justify-end gap-2">
        {count === 0 ? (
          <Button variant="ghost" className={CANCEL_CLASS} onClick={close}>{t("common.close")}</Button>
        ) : (
          <>
            <Button variant="ghost" className={CANCEL_CLASS} onClick={close} disabled={busy}>{t("common.cancel")}</Button>
            <Button onClick={() => preview && void run(createRequests, preview)} disabled={busy || !armed} data-testid="request-confirm-btn">
              {t("admin.plugins.request.confirm", { count })}
            </Button>
          </>
        )}
      </div>
    </Modal>
  );

  return { request, dialog };
}
