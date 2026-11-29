import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  useAdminPluginServiceListHistoryImportSourceUsers,
  useAdminPluginServiceGetHistoryImportMapping,
  useAdminPluginServiceSetHistoryImportMapping,
  useAdminPluginServiceStartHistoryImportPreview,
  useAdminPluginServiceGetHistoryImportPreview,
  useAdminPluginServiceApplyHistoryImport,
  useAdminPluginServiceDiscardHistoryImportPreview,
  useAdminPluginServiceGetHistoryImportStatus,
  getAdminPluginServiceGetHistoryImportMappingQueryKey,
  getAdminPluginServiceGetHistoryImportPreviewQueryKey,
  getAdminPluginServiceGetHistoryImportStatusQueryKey,
  useUserServiceListUsers,
  useUserServiceListAllProfiles,
  apiErrorMessage,
} from "@evey/api";
import type {
  V1HistoryImportMappingEntry,
  V1HistoryImportPreview,
  V1HistoryImportPreviewItem,
  V1HistoryImportPreviewUser,
  V1HistoryImportStatus,
  V1HistoryImportUnmatched,
} from "@evey/api";
import { toast } from "@evey/store";
import { Button } from "@/components/ui/Button";
import { Avatar } from "@/components/ui/Avatar";
import { Checkbox } from "@/components/ui/Checkbox";
import { Select } from "@/components/ui/Select";
import { Spinner } from "@/components/ui/Spinner";
import { useDemoLockFor } from "@/hooks/useDemoMode";

const STATUS_POLL_MS = 2000;
const BUSY_PHASES = new Set(["previewing", "applying"]);

// The stable reasons ApplyHistoryImport puts in a FailedPrecondition message.
const APPLY_REFUSALS: Record<string, string> = {
  preview_expired: "admin.plugin.historyImport.previewExpired",
  preview_stale: "admin.plugin.historyImport.previewStale",
  preview_missing: "admin.plugin.historyImport.previewMissing",
  mapping_changed: "admin.plugin.historyImport.mappingChanged",
};

type Choice = { name: string; userId: string; profileId: string };

// A language code in the UI language ("fr" -> "French"); the code itself when unknown.
function languageName(code: string, locale: string): string {
  try {
    return new Intl.DisplayNames([locale], { type: "language" }).of(code) ?? code;
  } catch {
    return code;
  }
}

function initialOf(name: string): string {
  return (name || "?").charAt(0).toUpperCase();
}

// Same route the profile switcher and the users panel use.
function profileAvatarUrl(p?: { id?: string; avatarPath?: string }): string | null {
  return p?.avatarPath && p.id ? `/api/v1/profiles/${p.id}/avatar` : null;
}

function pad2(n: number): string {
  return String(n).padStart(2, "0");
}

function unmatchedLabel(u: V1HistoryImportUnmatched): string {
  let s = u.title ?? "";
  if (u.year) s += ` (${u.year})`;
  if (u.kind === "episode") s += ` S${pad2(u.season ?? 0)}E${pad2(u.episode ?? 0)}`;
  return s;
}

function idsLabel(ids?: Record<string, string>): string {
  return Object.entries(ids ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => `${k} ${v}`)
    .join(", ");
}

function itemLabel(i: Pick<V1HistoryImportPreviewItem, "kind" | "title" | "seriesTitle" | "season" | "episode">): string {
  if (i.kind !== "episode") return i.title ?? "";
  const se = `S${pad2(i.season ?? 0)}E${pad2(i.episode ?? 0)}`;
  return [i.seriesTitle, se, i.title].filter(Boolean).join(" - ");
}

export function formatPosition(ms?: string | number): string {
  const total = Math.max(0, Math.floor(Number(ms ?? 0) / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  return h > 0 ? `${h}:${pad2(m)}:${pad2(s)}` : `${m}:${pad2(s)}`;
}

/** The refusal reason of a failed apply, when the server gave one. */
export function applyRefusal(err: unknown): string | null {
  const e = err as { message?: string; errorCode?: string } | null;
  const text = `${e?.errorCode ?? ""} ${e?.message ?? ""}`;
  return Object.keys(APPLY_REFUSALS).find((r) => text.includes(r)) ?? null;
}

// The mapping as the server stores it: mapped rows only, in a stable order.
function toEntries(choices: Record<string, Choice>): V1HistoryImportMappingEntry[] {
  return Object.entries(choices)
    .filter(([, c]) => c.userId && c.profileId)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([id, c]) => ({ sourceUserId: id, sourceUserName: c.name, userId: c.userId, profileId: c.profileId }));
}

function sameEntries(a: V1HistoryImportMappingEntry[], b: V1HistoryImportMappingEntry[]): boolean {
  const key = (e: V1HistoryImportMappingEntry) => `${e.sourceUserId}|${e.userId}|${e.profileId}`;
  const sa = a.map(key).sort();
  const sb = b.map(key).sort();
  return sa.length === sb.length && sa.every((x, i) => x === sb[i]);
}

const WARNING_BG = "bg-[var(--badge-warning-bg,rgba(120,53,15,0.3))]";

function Notice({ children, testId }: { children: ReactNode; testId?: string }) {
  return (
    <div
      className={`rounded border px-3 py-2 text-xs text-[var(--text)] border-[var(--badge-warning-text,#fde047)] ${WARNING_BG}`}
      role="alert"
      data-testid={testId}
    >
      {children}
    </div>
  );
}

/**
 * Watch history import for a plugin holding "history.import", in two steps:
 * map each user of the source server to an Evey profile, simulate (nothing is
 * written), review the result per user, then apply exactly what was shown.
 */
export function PluginHistoryImport({ pluginId }: { pluginId: string }) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const { lock: saveLock } = useDemoLockFor("/evey.v1.AdminPluginService/SetHistoryImportMapping");
  const { lock: simulateLock } = useDemoLockFor("/evey.v1.AdminPluginService/StartHistoryImportPreview");
  const { lock: applyLock } = useDemoLockFor("/evey.v1.AdminPluginService/ApplyHistoryImport");
  const { lock: discardLock } = useDemoLockFor("/evey.v1.AdminPluginService/DiscardHistoryImportPreview");
  const [loadRequested, setLoadRequested] = useState(false);
  const [polling, setPolling] = useState(false);
  const [choices, setChoices] = useState<Record<string, Choice>>({});
  const [excluded, setExcluded] = useState<Set<string>>(new Set());
  const [languageUsers, setLanguageUsers] = useState<Set<string>>(new Set());
  const [refusal, setRefusal] = useState<string | null>(null);

  const sourceUsers = useAdminPluginServiceListHistoryImportSourceUsers(pluginId, {
    query: { enabled: loadRequested, retry: false },
  });
  const { data: mapping, isLoading: mappingLoading } = useAdminPluginServiceGetHistoryImportMapping(pluginId);
  const { data: status } = useAdminPluginServiceGetHistoryImportStatus(pluginId, {
    query: { refetchInterval: polling ? STATUS_POLL_MS : false },
  });
  const { data: preview } = useAdminPluginServiceGetHistoryImportPreview(pluginId);
  const { data: userData } = useUserServiceListUsers();
  const { data: profileData } = useUserServiceListAllProfiles();
  const users = userData?.users ?? [];
  const profiles = profileData?.profiles ?? [];

  const saved = useMemo(() => mapping?.entries ?? [], [mapping]);
  const phase = status?.phase ?? "";
  const busy = BUSY_PHASES.has(phase) || !!status?.running;

  const invalidatePreview = () =>
    void queryClient.invalidateQueries({ queryKey: getAdminPluginServiceGetHistoryImportPreviewQueryKey(pluginId) });

  useEffect(() => {
    if (!mapping) return;
    const next: Record<string, Choice> = {};
    for (const e of mapping.entries ?? []) {
      if (!e.sourceUserId) continue;
      next[e.sourceUserId] = { name: e.sourceUserName ?? e.sourceUserId, userId: e.userId ?? "", profileId: e.profileId ?? "" };
    }
    setChoices(next);
  }, [mapping]);

  useEffect(() => {
    setPolling(busy);
  }, [busy]);

  // The simulation finished in the background: fetch the preview it built.
  const statusPreviewId = status?.previewId ?? "";
  const shownPreviewId = preview?.previewId ?? "";
  useEffect(() => {
    if (phase === "preview_ready" && statusPreviewId && statusPreviewId !== shownPreviewId) {
      void queryClient.invalidateQueries({ queryKey: getAdminPluginServiceGetHistoryImportPreviewQueryKey(pluginId) });
    }
  }, [phase, statusPreviewId, shownPreviewId, pluginId, queryClient]);

  // A new preview starts with every user included.
  const readyId = preview?.ready ? shownPreviewId : "";
  useEffect(() => {
    setExcluded(new Set());
    setLanguageUsers(new Set());
  }, [readyId]);

  useEffect(() => {
    if (sourceUsers.error) {
      toast.error(apiErrorMessage(sourceUsers.error as Error, t, t("admin.plugin.historyImport.loadFailed")));
    }
  }, [sourceUsers.error, t]);

  const save = useAdminPluginServiceSetHistoryImportMapping({
    mutation: {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: getAdminPluginServiceGetHistoryImportMappingQueryKey(pluginId) });
        toast.success(t("admin.plugin.historyImport.saved"));
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t("admin.plugin.historyImport.saveFailed"))),
    },
  });
  const simulate = useAdminPluginServiceStartHistoryImportPreview({
    mutation: {
      onSuccess: (res: V1HistoryImportStatus) => {
        queryClient.setQueryData(getAdminPluginServiceGetHistoryImportStatusQueryKey(pluginId), res);
        setRefusal(null);
        setPolling(true);
        invalidatePreview();
        toast.success(t("admin.plugin.historyImport.simulateStarted"));
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t("admin.plugin.historyImport.simulateFailed"))),
    },
  });
  const apply = useAdminPluginServiceApplyHistoryImport({
    mutation: {
      onSuccess: (res: V1HistoryImportStatus) => {
        queryClient.setQueryData(getAdminPluginServiceGetHistoryImportStatusQueryKey(pluginId), res);
        setRefusal(null);
        setPolling(BUSY_PHASES.has(res.phase ?? "") || !!res.running);
        invalidatePreview();
        toast.success(t("admin.plugin.historyImport.applied"));
      },
      onError: (err: Error) => {
        const reason = applyRefusal(err);
        if (reason) {
          setRefusal(reason);
          return;
        }
        toast.error(apiErrorMessage(err, t, t("admin.plugin.historyImport.applyFailed")));
      },
    },
  });
  const discard = useAdminPluginServiceDiscardHistoryImportPreview({
    mutation: {
      onSuccess: () => {
        setRefusal(null);
        invalidatePreview();
        void queryClient.invalidateQueries({ queryKey: getAdminPluginServiceGetHistoryImportStatusQueryKey(pluginId) });
        toast.success(t("admin.plugin.historyImport.discarded"));
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t("admin.plugin.historyImport.discardFailed"))),
    },
  });

  if (mappingLoading) {
    return <div className="flex justify-center py-3"><Spinner /></div>;
  }

  // Server's users first, then mapped ones it no longer lists.
  const listed = sourceUsers.data?.users ?? [];
  const listedIds = new Set(listed.map((u) => u.id ?? ""));
  const rows = [
    ...listed.filter((u) => u.id).map((u) => ({ id: u.id!, name: u.name || u.id!, gone: false })),
    ...Object.entries(choices)
      .filter(([id]) => !listedIds.has(id))
      .map(([id, c]) => ({ id, name: c.name, gone: sourceUsers.isSuccess })),
  ];

  // A source user with no saved entry starts on the server's suggestion; it is
  // only a proposal until "Save mapping" stores it.
  const savedIds = new Set(saved.map((e) => e.sourceUserId ?? ""));
  const suggestions: Record<string, Choice> = {};
  for (const u of listed) {
    const id = u.id ?? "";
    if (!id || savedIds.has(id) || choices[id] || !u.suggestedUserId) continue;
    const own = profiles.filter((p) => p.userId === u.suggestedUserId);
    const profileId = own.some((p) => p.id === u.suggestedProfileId) ? u.suggestedProfileId! : (own.find((p) => p.isDefault) ?? own[0])?.id ?? "";
    if (!profileId) continue;
    suggestions[id] = { name: u.name || id, userId: u.suggestedUserId, profileId };
  }
  const effective = { ...suggestions, ...choices };
  const isSuggested = (id: string) => {
    const u = listed.find((x) => x.id === id);
    return !savedIds.has(id) && !!u?.suggestedUserId && effective[id]?.userId === u.suggestedUserId;
  };
  const entries = toEntries(effective);
  const dirty = !sameEntries(entries, saved);
  const simulateBlocked = saved.length === 0 ? "empty" : dirty ? "unsaved" : null;

  const pickUser = (id: string, name: string, userId: string) => {
    const own = profiles.filter((p) => p.userId === userId);
    const def = own.find((p) => p.isDefault) ?? own[0];
    setChoices((cur) => ({ ...cur, [id]: { name, userId, profileId: userId ? def?.id ?? "" : "" } }));
  };
  const pickProfile = (id: string, profileId: string) =>
    setChoices((cur) => ({ ...cur, [id]: { ...(cur[id] ?? effective[id]), profileId } }));

  const userOptions = [
    { value: "", label: t("admin.plugin.historyImport.doNotImport") },
    ...users.map((u) => ({ value: u.id ?? "", label: u.username ?? u.id ?? "" })),
  ];

  const toggleLanguages = (sourceUserId: string, on: boolean) =>
    setLanguageUsers((cur) => {
      const next = new Set(cur);
      if (on) next.add(sourceUserId);
      else next.delete(sourceUserId);
      return next;
    });

  const toggleUser = (sourceUserId: string, include: boolean) =>
    setExcluded((cur) => {
      const next = new Set(cur);
      if (include) next.delete(sourceUserId);
      else next.add(sourceUserId);
      return next;
    });

  const runSimulate = () => simulate.mutate({ pluginId, data: {} });
  const simulateDisabled = !!simulateLock.disabled || !!simulateBlocked || busy;
  const readyPreview = preview?.ready && !busy ? preview : undefined;
  const allExcluded = !!readyPreview && excluded.size >= (readyPreview.users?.length ?? 0);

  return (
    <div className="flex flex-col gap-4" data-testid="plugin-history-import">
      <p className="text-xs text-[var(--text-muted)]">{t("admin.plugin.historyImport.description")}</p>

      <section className="flex flex-col gap-3" aria-label={t("admin.plugin.historyImport.mappingTitle")}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-[var(--text)]">{t("admin.plugin.historyImport.mappingTitle")}</h3>
          <Button
            variant="secondary"
            onClick={() => (loadRequested ? void sourceUsers.refetch() : setLoadRequested(true))}
            loading={sourceUsers.isFetching}
            data-testid="history-load-users"
          >
            {t("admin.plugin.historyImport.loadUsers")}
          </Button>
        </div>

        {rows.length === 0 ? (
          <p className="text-xs text-[var(--text-muted)]">{t("admin.plugin.historyImport.noUsers")}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm" data-testid="history-mapping-table">
              <thead>
                <tr className="text-left text-xs text-[var(--text-muted)]">
                  <th className="py-1 pr-2 font-medium">{t("admin.plugin.historyImport.sourceUser")}</th>
                  <th className="py-1 pr-2 font-medium">{t("admin.plugin.historyImport.eveyUser")}</th>
                  <th className="py-1 font-medium">{t("admin.plugin.historyImport.profile")}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => {
                  const c = effective[r.id] ?? { name: r.name, userId: "", profileId: "" };
                  const own = profiles.filter((p) => p.userId === c.userId);
                  const src = listed.find((u) => u.id === r.id);
                  const chosenProfile = own.find((p) => p.id === c.profileId);
                  const langs = [
                    src?.audioLanguage && t("admin.plugin.historyImport.langAudio", { lang: languageName(src.audioLanguage, i18n.language) }),
                    src?.subtitleLanguage && t("admin.plugin.historyImport.langSubtitles", { lang: languageName(src.subtitleLanguage, i18n.language) }),
                    src?.subtitleMode && t("admin.plugin.historyImport.langMode", { mode: src.subtitleMode }),
                  ].filter(Boolean);
                  return (
                    <tr key={r.id} className="border-t border-[var(--border)] align-middle" data-testid={`history-row-${r.id}`}>
                      <td className="py-2 pr-2 text-[var(--text)] break-all min-w-[8rem]">
                        <div className="flex items-center gap-2">
                          <span data-testid={`history-source-avatar-${r.id}`} className="shrink-0">
                            <Avatar initial={initialOf(r.name)} imageUrl={src?.avatarDataUrl || null} size={28} />
                          </span>
                          <span className="min-w-0">
                            {r.name}
                            {langs.length > 0 && (
                              <span className="block text-xs text-[var(--text-muted)]" data-testid={`history-languages-${r.id}`}>
                                {langs.join(" - ")}
                              </span>
                            )}
                          </span>
                        </div>
                        {r.gone && (
                          <span className="block text-xs text-[var(--text-muted)]">{t("admin.plugin.historyImport.noLongerListed")}</span>
                        )}
                      </td>
                      <td className="py-2 pr-2 min-w-[10rem]">
                        <Select
                          aria-label={t("admin.plugin.historyImport.eveyUser")}
                          value={c.userId}
                          onChange={(v) => pickUser(r.id, r.name, v)}
                          options={userOptions}
                          data-testid={`history-user-${r.id}`}
                        />
                        {isSuggested(r.id) && (
                          <span className="block text-xs text-[var(--text-muted)]" data-testid={`history-suggested-${r.id}`}>
                            {t("admin.plugin.historyImport.suggested")}
                          </span>
                        )}
                      </td>
                      <td className="py-2 min-w-[10rem]">
                        <div className="flex items-center gap-2">
                          {chosenProfile && (
                            <span data-testid={`history-profile-avatar-${r.id}`} className="shrink-0">
                              <Avatar initial={initialOf(chosenProfile.name ?? "")} imageUrl={profileAvatarUrl(chosenProfile)} size={28} />
                            </span>
                          )}
                          <div className="min-w-0 flex-1">
                        <Select
                          aria-label={t("admin.plugin.historyImport.profile")}
                          value={c.profileId}
                          onChange={(v) => pickProfile(r.id, v)}
                          options={own.map((p) => ({ value: p.id ?? "", label: p.name ?? p.id ?? "" }))}
                          placeholder={t("admin.plugin.historyImport.profile")}
                          disabled={!c.userId}
                          data-testid={`history-profile-${r.id}`}
                        />
                          </div>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}

        <div className="flex flex-wrap justify-end items-center gap-2">
          {simulateBlocked && (
            <span className="text-xs text-[var(--text-muted)]" data-testid="history-simulate-hint">
              {t(simulateBlocked === "empty" ? "admin.plugin.historyImport.simulateHintEmpty" : "admin.plugin.historyImport.simulateHintUnsaved")}
            </span>
          )}
          <Button
            variant="secondary"
            onClick={() => save.mutate({ pluginId, data: { entries } })}
            loading={save.isPending}
            data-testid="history-save"
            {...saveLock}
            disabled={!!saveLock.disabled || !dirty || busy}
          >
            {t("admin.plugin.historyImport.save")}
          </Button>
          <Button
            onClick={runSimulate}
            loading={simulate.isPending}
            data-testid="history-simulate"
            {...simulateLock}
            disabled={simulateDisabled}
          >
            {t("admin.plugin.historyImport.simulate")}
          </Button>
        </div>
        <p className="text-xs text-[var(--text-muted)]">{t("admin.plugin.historyImport.simulateHint")}</p>
      </section>

      {busy && <HistoryImportProgress status={status} />}

      {refusal && (
        <Notice testId="history-refusal">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span>{t(APPLY_REFUSALS[refusal])}</span>
            <Button
              variant="secondary"
              onClick={runSimulate}
              loading={simulate.isPending}
              data-testid="history-simulate-again"
              {...simulateLock}
              disabled={simulateDisabled}
            >
              {t("admin.plugin.historyImport.simulateAgain")}
            </Button>
          </div>
        </Notice>
      )}

      {readyPreview && (
        <HistoryImportPreviewView
          preview={readyPreview}
          excluded={excluded}
          onToggle={toggleUser}
          languageUsers={languageUsers}
          onToggleLanguages={toggleLanguages}
          mappingDirty={dirty}
          footer={
            <div className="flex flex-wrap justify-end items-center gap-2">
              {allExcluded && (
                <span className="text-xs text-[var(--text-muted)]" data-testid="history-apply-hint">
                  {t("admin.plugin.historyImport.applyHintNone")}
                </span>
              )}
              <Button
                variant="ghost"
                onClick={() => discard.mutate({ pluginId })}
                loading={discard.isPending}
                data-testid="history-discard"
                {...discardLock}
              >
                {t("admin.plugin.historyImport.discard")}
              </Button>
              <Button
                onClick={() =>
                  apply.mutate({
                    pluginId,
                    data: {
                      previewId: readyPreview.previewId ?? "",
                      excludedSourceUserIds: [...excluded].sort(),
                      // An excluded user is never sent, even when its box was checked.
                      languageSourceUserIds: [...languageUsers].filter((id) => !excluded.has(id)).sort(),
                    },
                  })
                }
                loading={apply.isPending}
                data-testid="history-apply"
                {...applyLock}
                disabled={!!applyLock.disabled || allExcluded}
              >
                {t("admin.plugin.historyImport.apply")}
              </Button>
            </div>
          }
        />
      )}

      {!busy && !readyPreview && <HistoryImportReport status={status} />}
    </div>
  );
}

function HistoryImportProgress({ status }: { status?: V1HistoryImportStatus }) {
  const { t } = useTranslation();
  if (!status) return null;
  const applying = status.phase === "applying";
  return (
    <div className="flex flex-col gap-1 border-t border-[var(--border)] pt-3 text-sm" data-testid="history-progress">
      <p className="flex items-center gap-2 text-[var(--text)]">
        <Spinner />
        {applying
          ? t("admin.plugin.historyImport.applying")
          : t("admin.plugin.historyImport.previewing", { done: status.usersDone ?? 0, total: status.usersTotal ?? 0 })}
      </p>
      {!applying && status.currentSourceUser && (
        <p className="text-xs text-[var(--text-muted)]">
          {t("admin.plugin.historyImport.currentUser", { name: status.currentSourceUser })}
        </p>
      )}
      {!applying && (
        <p className="text-xs text-[var(--text-muted)]">
          {t("admin.plugin.historyImport.recordsReceived", { received: status.received ?? 0 })}
        </p>
      )}
    </div>
  );
}

function Count({ label, value, testId, highlight }: { label: string; value?: number; testId: string; highlight?: boolean }) {
  return (
    <div
      className={`flex flex-col rounded px-2 py-1 ${highlight ? WARNING_BG : "bg-[var(--surface-raised)]"}`}
      data-testid={testId}
      data-highlight={highlight ? "true" : undefined}
    >
      <span className="text-[11px] text-[var(--text-muted)]">{label}</span>
      <span className="text-sm font-semibold text-[var(--text)]">{value ?? 0}</span>
    </div>
  );
}

function changeText(item: V1HistoryImportPreviewItem, t: (k: string, o?: Record<string, unknown>) => string): string {
  switch (item.change) {
    case "watched":
      return t("admin.plugin.historyImport.changeWatched");
    case "position_new":
      return t("admin.plugin.historyImport.changePositionNew", { to: formatPosition(item.finalPositionMs) });
    case "position_replaced":
      return t("admin.plugin.historyImport.changePositionReplaced", {
        from: formatPosition(item.eveyPositionMs),
        to: formatPosition(item.finalPositionMs),
      });
    default:
      return t("admin.plugin.historyImport.changePlayCount", { from: item.eveyPlayCount ?? 0, to: item.finalPlayCount ?? 0 });
  }
}

function PreviewUserCard({
  user,
  included,
  onToggle,
  languagesChecked,
  onToggleLanguages,
}: {
  user: V1HistoryImportPreviewUser;
  included: boolean;
  onToggle: (include: boolean) => void;
  languagesChecked: boolean;
  onToggleLanguages: (on: boolean) => void;
}) {
  const { t, i18n } = useTranslation();
  const none = t("admin.plugin.historyImport.languagesNone");
  const name = (code?: string) => (code ? languageName(code, i18n.language) : none);
  const languageParts = [
    user.sourceAudioLanguage &&
      t("admin.plugin.historyImport.languagesDiffAudio", { from: name(user.profileAudioLanguage), to: name(user.sourceAudioLanguage) }),
    user.sourceSubtitleLanguage &&
      t("admin.plugin.historyImport.languagesDiffSubtitles", { from: name(user.profileSubtitleLanguage), to: name(user.sourceSubtitleLanguage) }),
  ].filter(Boolean);
  const id = user.sourceUserId ?? "";
  const items = user.items ?? [];
  const unmatchedItems = user.unmatchedItems ?? [];
  const divergentItems = user.divergentItems ?? [];
  const tf = (k: string, o?: Record<string, unknown>) => t(k, o ?? {}) as string;
  return (
    <div
      className={`flex flex-col gap-2 rounded border border-[var(--border)] px-3 py-2 ${included ? "" : "opacity-60"}`}
      data-testid={`history-preview-user-${id}`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="text-sm text-[var(--text)] min-w-0">
          <span className="font-semibold break-all">{user.sourceUserName || id}</span>{" "}
          <span className="text-[var(--text-muted)]">
            {t("admin.plugin.historyImport.userTarget", { user: user.userName ?? "", profile: user.profileName ?? "" })}
          </span>
          {!included && (
            <span className="ml-2 text-xs text-[var(--text-muted)]">({t("admin.plugin.historyImport.excluded")})</span>
          )}
        </div>
        <Checkbox
          label={t("admin.plugin.historyImport.include")}
          checked={included}
          onChange={onToggle}
          data-testid={`history-include-${id}`}
        />
      </div>
      <div className="grid gap-1.5 grid-cols-2 sm:grid-cols-4">
        <Count label={t("admin.plugin.historyImport.countNewlyWatched")} value={user.newlyWatched} testId={`history-count-watched-${id}`} />
        <Count label={t("admin.plugin.historyImport.countAlreadyWatched")} value={user.alreadyWatched} testId={`history-count-already-${id}`} />
        <Count label={t("admin.plugin.historyImport.countPositionsNew")} value={user.positionsNew} testId={`history-count-posnew-${id}`} />
        <Count
          label={t("admin.plugin.historyImport.countPositionsReplaced")}
          value={user.positionsReplaced}
          testId={`history-count-replaced-${id}`}
          highlight={(user.positionsReplaced ?? 0) > 0}
        />
        <Count label={t("admin.plugin.historyImport.countPositionsKept")} value={user.positionsKept} testId={`history-count-kept-${id}`} />
        <Count label={t("admin.plugin.historyImport.countPlayCounts")} value={user.playCountsRaised} testId={`history-count-plays-${id}`} />
        <Count label={t("admin.plugin.historyImport.unmatched")} value={user.unmatched} testId={`history-count-unmatched-${id}`} />
        <Count label={t("admin.plugin.historyImport.ignored")} value={user.ignored} testId={`history-count-ignored-${id}`} />
      </div>
      {user.languagesChange && (
        <div className="flex flex-col gap-1" data-testid={`history-languages-change-${id}`}>
          <p className="text-xs text-[var(--text)]">
            {t("admin.plugin.historyImport.languagesLabel")}: {languageParts.join(", ")}
          </p>
          <Checkbox
            label={t("admin.plugin.historyImport.applyLanguages")}
            checked={languagesChecked}
            onChange={onToggleLanguages}
            data-testid={`history-apply-languages-${id}`}
          />
        </div>
      )}
      <p className="text-xs text-[var(--text-muted)]" data-testid={`history-match-methods-${id}`}>
        {t("admin.plugin.historyImport.matchMethods", {
          file: user.matchedByFile ?? 0,
          ids: user.matchedByIds ?? 0,
          title: user.matchedByTitle ?? 0,
        })}
      </p>
      {divergentItems.length > 0 && (
        <details>
          <summary className="cursor-pointer text-xs text-[var(--text-muted)]">
            {t("admin.plugin.historyImport.divergentList", { shown: divergentItems.length, total: user.divergentIds ?? divergentItems.length })}
          </summary>
          <p className="text-xs text-[var(--text-muted)] mt-1">{t("admin.plugin.historyImport.divergentHelp")}</p>
          <ul className="flex flex-col gap-0.5 mt-1 text-xs" data-testid={`history-divergent-${id}`}>
            {divergentItems.map((d, i) => (
              <li key={`${d.mediaItemId ?? ""}-${i}`} className="flex flex-wrap justify-between gap-x-3 px-1.5 py-0.5">
                <span className="text-[var(--text)] break-all">{itemLabel(d)}</span>
                <span className="text-[var(--text-muted)] break-all">
                  {t("admin.plugin.historyImport.divergentSource", { title: d.sourceTitle ?? "", ids: idsLabel(d.sourceIds), evey: idsLabel(d.eveyIds) })}
                </span>
              </li>
            ))}
          </ul>
          {user.divergentTruncated && (
            <p className="text-xs text-[var(--text-muted)] mt-1">{t("admin.plugin.historyImport.truncated")}</p>
          )}
        </details>
      )}
      {items.length > 0 && (
        <details>
          <summary className="cursor-pointer text-xs text-[var(--text-muted)]">
            {t("admin.plugin.historyImport.itemsList", { shown: items.length, total: user.changes ?? items.length })}
          </summary>
          <ul className="flex flex-col gap-0.5 mt-1 text-xs" data-testid={`history-items-${id}`}>
            {items.map((it, i) => (
              <li
                key={`${it.mediaItemId ?? ""}-${i}`}
                className={`flex flex-wrap justify-between gap-x-3 rounded px-1.5 py-0.5 ${it.change === "position_replaced" ? WARNING_BG : ""}`}
                data-change={it.change}
              >
                <span className="text-[var(--text)] break-all">{itemLabel(it)}</span>
                <span className="text-[var(--text-muted)]">{changeText(it, tf)}</span>
              </li>
            ))}
          </ul>
          {user.itemsTruncated && (
            <p className="text-xs text-[var(--text-muted)] mt-1">{t("admin.plugin.historyImport.truncated")}</p>
          )}
        </details>
      )}
      {unmatchedItems.length > 0 && (
        <details>
          <summary className="cursor-pointer text-xs text-[var(--text-muted)]">
            {t("admin.plugin.historyImport.unmatchedList", { shown: unmatchedItems.length, total: user.unmatched ?? unmatchedItems.length })}
          </summary>
          <ul className="list-disc pl-5 mt-1 text-xs" data-testid={`history-unmatched-${id}`}>
            {unmatchedItems.map((u, i) => <li key={i}>{unmatchedLabel(u)}</li>)}
          </ul>
        </details>
      )}
    </div>
  );
}

function SkippedAndErrors({
  skipped,
  errors,
  testPrefix,
}: {
  skipped: { sourceUserId?: string; sourceUserName?: string; records?: number }[];
  errors: string[];
  testPrefix: string;
}) {
  const { t } = useTranslation();
  return (
    <>
      {skipped.length > 0 && (
        <div className="text-xs">
          <p className="font-semibold text-[var(--text-muted)]">{t("admin.plugin.historyImport.skippedUsers")}</p>
          <ul className="list-disc pl-5 mt-1" data-testid={`${testPrefix}-skipped`}>
            {skipped.map((s) => (
              <li key={s.sourceUserId ?? s.sourceUserName}>
                {t("admin.plugin.historyImport.skippedUser", { name: s.sourceUserName || s.sourceUserId || "", records: s.records ?? 0 })}
              </li>
            ))}
          </ul>
        </div>
      )}
      {errors.length > 0 && (
        <div className="text-xs" role="alert">
          <p className="font-semibold text-[var(--color-danger)]">{t("admin.plugin.historyImport.errors")}</p>
          <ul className="list-disc pl-5 mt-1 text-[var(--text)]" data-testid={`${testPrefix}-errors`}>
            {errors.map((e, i) => <li key={i} className="break-all">{e}</li>)}
          </ul>
        </div>
      )}
    </>
  );
}

function HistoryImportPreviewView({
  preview,
  excluded,
  onToggle,
  languageUsers,
  onToggleLanguages,
  mappingDirty,
  footer,
}: {
  preview: V1HistoryImportPreview;
  excluded: Set<string>;
  onToggle: (sourceUserId: string, include: boolean) => void;
  languageUsers: Set<string>;
  onToggleLanguages: (sourceUserId: string, on: boolean) => void;
  mappingDirty: boolean;
  footer: ReactNode;
}) {
  const { t } = useTranslation();
  const users = preview.users ?? [];
  const expires = preview.expiresAt ? new Date(preview.expiresAt) : null;
  const expired = !!expires && expires.getTime() <= Date.now();
  return (
    <section className="flex flex-col gap-3 border-t border-[var(--border)] pt-3" data-testid="history-preview">
      <h3 className="text-sm font-semibold text-[var(--text)]">{t("admin.plugin.historyImport.preview")}</h3>
      <p className="text-sm text-[var(--text)]" data-testid="history-preview-totals">
        {(preview.changes ?? 0) === 0
          ? t("admin.plugin.historyImport.noChanges")
          : t("admin.plugin.historyImport.totals", { changes: preview.changes ?? 0, replaced: preview.positionsReplaced ?? 0 })}
      </p>
      {expires && !expired && (
        <p className="text-xs text-[var(--text-muted)]" data-testid="history-preview-expires">
          {t("admin.plugin.historyImport.previewExpires", { when: expires.toLocaleTimeString() })}
        </p>
      )}
      {expired && <Notice testId="history-preview-expired">{t("admin.plugin.historyImport.previewExpired")}</Notice>}
      {mappingDirty && <Notice testId="history-preview-mapping-dirty">{t("admin.plugin.historyImport.previewMappingEdited")}</Notice>}
      <div className="flex flex-col gap-2">
        {users.map((u) => (
          <PreviewUserCard
            key={u.sourceUserId}
            user={u}
            included={!excluded.has(u.sourceUserId ?? "")}
            onToggle={(include) => onToggle(u.sourceUserId ?? "", include)}
            languagesChecked={languageUsers.has(u.sourceUserId ?? "")}
            onToggleLanguages={(on) => onToggleLanguages(u.sourceUserId ?? "", on)}
          />
        ))}
      </div>
      <SkippedAndErrors skipped={preview.skippedUsers ?? []} errors={preview.errors ?? []} testPrefix="history-preview" />
      {footer}
    </section>
  );
}

function HistoryImportReport({ status }: { status?: V1HistoryImportStatus }) {
  const { t } = useTranslation();
  if (!status) return null;
  if (status.neverRun) {
    return <p className="text-xs text-[var(--text-muted)]" data-testid="history-never-run">{t("admin.plugin.historyImport.neverRun")}</p>;
  }
  // Only an applied import has a report to show.
  if (status.phase && status.phase !== "applied") return null;
  const unmatchedItems = status.unmatchedItems ?? [];
  return (
    <div className="flex flex-col gap-2 border-t border-[var(--border)] pt-3 text-sm" data-testid="history-report">
      <p className="text-xs font-semibold text-[var(--text-muted)]">{t("admin.plugin.historyImport.report")}</p>
      <p className="text-xs text-[var(--text-muted)]">
        {status.startedAt && t("admin.plugin.historyImport.startedAt", { when: new Date(status.startedAt).toLocaleString() })}
        {status.finishedAt && <> - {t("admin.plugin.historyImport.finishedAt", { when: new Date(status.finishedAt).toLocaleString() })}</>}
      </p>
      <div className="flex flex-wrap gap-x-4 gap-y-1">
        <span data-testid="history-imported">{t("admin.plugin.historyImport.imported")}: {status.imported ?? 0}</span>
        <span data-testid="history-unmatched">{t("admin.plugin.historyImport.unmatched")}: {status.unmatched ?? 0}</span>
        <span data-testid="history-ignored">{t("admin.plugin.historyImport.ignored")}: {status.ignored ?? 0}</span>
      </div>
      {unmatchedItems.length > 0 && (
        <details>
          <summary className="cursor-pointer text-xs text-[var(--text-muted)]">
            {t("admin.plugin.historyImport.unmatchedList", { shown: unmatchedItems.length, total: status.unmatched ?? unmatchedItems.length })}
          </summary>
          <ul className="list-disc pl-5 mt-1 text-xs" data-testid="history-unmatched-list">
            {unmatchedItems.map((u, i) => (
              <li key={i}>
                <span className="text-[var(--text-muted)]">{u.sourceUserName}:</span> {unmatchedLabel(u)}
              </li>
            ))}
          </ul>
        </details>
      )}
      <SkippedAndErrors skipped={status.skippedUsers ?? []} errors={status.errors ?? []} testPrefix="history" />
    </div>
  );
}
