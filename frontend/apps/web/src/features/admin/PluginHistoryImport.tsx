import { Fragment, useEffect, useMemo, useState, type ReactNode } from "react";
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
  V1HistoryImportAppliedUser,
  V1HistoryImportMappingEntry,
  V1HistoryImportPreview,
  V1HistoryImportPreviewItem,
  V1HistoryImportPreviewUser,
  V1HistoryImportStatus,
  V1HistoryImportUnmatched,
  V1HistoryImportUserChoice,
} from "@evey/api";
import { toast } from "@evey/store";
import { CircleCheck } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { Avatar } from "@/components/ui/Avatar";
import { Checkbox } from "@/components/ui/Checkbox";
import { Callout, WARNING_TINT } from "@/components/ui/Callout";
import { Select } from "@/components/ui/Select";
import { Spinner } from "@/components/ui/Spinner";
import { useDemoLockFor } from "@/hooks/useDemoMode";
import { uiLocale } from "@/utils/uiLocale";

const STATUS_POLL_MS = 2000;
const BUSY_PHASES = new Set(["previewing", "applying"]);
const K = "admin.plugin.historyImport";
// On a narrow screen the mapping table has no header row: each list carries its own label.
const STACKED_CELL =
  "max-sm:block max-sm:min-w-0 max-sm:pr-0 max-sm:before:mb-1 max-sm:before:block max-sm:before:text-xs max-sm:before:text-[var(--text-muted)] max-sm:before:content-[attr(data-label)]";

// Subtitle modes that are a source's default (Jellyfin "Default", Plex 0).
const DEFAULT_SUBTITLE_MODES = new Set(["default", "0"]);

// The stable reasons ApplyHistoryImport puts in a FailedPrecondition message.
const APPLY_REFUSALS: Record<string, string> = {
  preview_expired: `${K}.previewExpired`,
  preview_stale: `${K}.previewStale`,
  preview_missing: `${K}.previewMissing`,
  mapping_changed: `${K}.mappingChanged`,
};

type Choice = { name: string; userId: string; profileId: string };
type Tfn = (key: string, opts?: Record<string, unknown>) => string;

/** The opt-in categories of an apply; languages travel apart from the choices. */
export type Category = "languages" | "favorites" | "ratings" | "playlists" | "avatar" | "parental" | "libraryAccess";
const CHOICE_CATEGORIES = ["favorites", "ratings", "playlists", "avatar", "parental", "libraryAccess"] as const;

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

function episodeCode(season?: number, episode?: number): string {
  return `S${pad2(season ?? 0)}E${pad2(episode ?? 0)}`;
}

function unmatchedLabel(u: V1HistoryImportUnmatched): string {
  let s = u.title ?? "";
  if (u.year) s += ` (${u.year})`;
  if (u.kind === "episode") s += ` ${episodeCode(u.season, u.episode)}`;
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
  return [i.seriesTitle, episodeCode(i.season, i.episode), i.title].filter(Boolean).join(" ");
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

// "limited to 12+, blocked tags: x, y", or "no limit".
function parentalText(t: Tfn, has?: boolean, age?: number, tags?: string[]): string {
  const parts: string[] = [];
  if (has) parts.push(age ? t(`${K}.parentalAge`, { age }) : t(`${K}.parentalLimited`));
  if (tags && tags.length > 0) parts.push(t(`${K}.parentalTags`, { tags: tags.join(", ") }));
  return parts.length > 0 ? parts.join(", ") : t(`${K}.parentalNone`);
}

// "all libraries", or the names, the ones Evey has no counterpart for marked.
function librariesText(t: Tfn, all?: boolean, names?: string[], unresolved?: string[]): string {
  if (all) return t(`${K}.librariesAll`);
  const list = [...(names ?? []), ...(unresolved ?? []).map((n) => t(`${K}.notInEvey`, { name: n }))];
  return list.length > 0 ? list.join(", ") : t(`${K}.librariesNone`);
}

/** The opt-in categories that would write something for this user. */
export function doableCategories(u: V1HistoryImportPreviewUser): Set<Category> {
  const out = new Set<Category>();
  if (u.languagesChange) out.add("languages");
  if ((u.favoritesNew ?? 0) > 0) out.add("favorites");
  if ((u.ratingsNew ?? 0) > 0) out.add("ratings");
  if ((u.playlists ?? []).some((p) => !p.exists || (p.itemsNew ?? 0) > 0)) out.add("playlists");
  if (u.avatarAvailable) out.add("avatar");
  if (u.parentalChange) out.add("parental");
  if (u.libraryAccessChange) out.add("libraryAccess");
  return out;
}

type Part = { key: string; text: string; warn?: boolean };
type MainCounts = Pick<
  V1HistoryImportPreviewUser,
  "newlyWatched" | "positionsNew" | "positionsReplaced" | "playCountsRaised" | "lastPlayedUpdated" | "alreadyWatched"
>;

const PART_KEYS: [keyof MainCounts, string, boolean?][] = [
  ["newlyWatched", "partWatched"],
  ["positionsNew", "partPositionsNew"],
  ["positionsReplaced", "partPositionsReplaced", true],
  ["playCountsRaised", "partPlayCounts"],
  ["lastPlayedUpdated", "partLastPlayed"],
  ["alreadyWatched", "partAlready"],
];

/**
 * The non-zero main numbers as phrases; "already up to date" only when asked.
 * done: the past tense of an applied import ("became watched").
 */
export function countParts(c: MainCounts, t: Tfn, locale: string, withAlready: boolean, done = false): Part[] {
  const nf = new Intl.NumberFormat(locale);
  return PART_KEYS.filter(([k]) => (withAlready || k !== "alreadyWatched") && (c[k] ?? 0) > 0).map(([k, key, warn]) => ({
    key: k,
    text: t(`${K}.${done ? `done${key[0].toUpperCase()}${key.slice(1)}` : key}`, { count: c[k] ?? 0, n: nf.format(c[k] ?? 0) }),
    warn,
  }));
}

// The opt-in categories an apply wrote: counted ones, then yes or no ones.
const DONE_COUNTS: [keyof V1HistoryImportAppliedUser, string][] = [
  ["favoritesAdded", "doneFavorites"],
  ["ratingsSet", "doneRatings"],
  ["playlistsCreated", "donePlaylistsCreated"],
  ["playlistsCompleted", "donePlaylistsCompleted"],
];
const DONE_FLAGS: [keyof V1HistoryImportAppliedUser, string][] = [
  ["languages", "doneLanguages"],
  ["avatar", "doneAvatar"],
  ["parental", "doneParental"],
  ["libraryAccess", "doneLibraryAccess"],
];

/** What an applied import wrote for one user, as phrases, the zero ones left out. */
export function appliedParts(u: V1HistoryImportAppliedUser, t: Tfn, locale: string): Part[] {
  const nf = new Intl.NumberFormat(locale);
  const parts = countParts(u, t, locale, false, true);
  for (const [k, key] of DONE_COUNTS) {
    const n = Number(u[k] ?? 0);
    if (n > 0) parts.push({ key: String(k), text: t(`${K}.${key}`, { count: n, n: nf.format(n) }) });
  }
  for (const [k, key] of DONE_FLAGS) if (u[k]) parts.push({ key: String(k), text: t(`${K}.${key}`) });
  return parts;
}

function sumCounts(users: V1HistoryImportPreviewUser[]): MainCounts {
  const out: Required<MainCounts> = {
    newlyWatched: 0, positionsNew: 0, positionsReplaced: 0, playCountsRaised: 0, lastPlayedUpdated: 0, alreadyWatched: 0,
  };
  for (const u of users) for (const k of Object.keys(out) as (keyof MainCounts)[]) out[k] += u[k] ?? 0;
  return out;
}

export type ChangeGroup =
  | { type: "film"; item: V1HistoryImportPreviewItem }
  | { type: "series"; series: string; items: V1HistoryImportPreviewItem[] };

/** Films one by one, episodes gathered under their series in first-seen order. */
export function groupChanges(items: V1HistoryImportPreviewItem[]): ChangeGroup[] {
  const out: ChangeGroup[] = [];
  const bySeries = new Map<string, Extract<ChangeGroup, { type: "series" }>>();
  for (const it of items) {
    if (it.kind !== "episode") {
      out.push({ type: "film", item: it });
      continue;
    }
    const series = it.seriesTitle ?? "";
    let g = bySeries.get(series);
    if (!g) {
      g = { type: "series", series, items: [] };
      bySeries.set(series, g);
      out.push(g);
    }
    g.items.push(it);
  }
  for (const g of bySeries.values()) {
    g.items.sort((a, b) => (a.season ?? 0) - (b.season ?? 0) || (a.episode ?? 0) - (b.episode ?? 0));
  }
  return out;
}

const GROUP_KEYS: Record<string, [string, boolean?]> = {
  watched: ["epWatched"],
  position_new: ["partPositionsNew"],
  position_replaced: ["partPositionsReplaced", true],
  play_count: ["partPlayCounts"],
  last_played: ["partLastPlayed"],
};

function seriesParts(items: V1HistoryImportPreviewItem[], t: Tfn, locale: string): Part[] {
  const counts = new Map<string, number>();
  for (const it of items) {
    const c = GROUP_KEYS[it.change ?? ""] ? it.change! : "play_count";
    counts.set(c, (counts.get(c) ?? 0) + 1);
  }
  const nf = new Intl.NumberFormat(locale);
  return Object.keys(GROUP_KEYS)
    .filter((c) => counts.has(c))
    .map((c) => {
      const [key, warn] = GROUP_KEYS[c];
      const n = counts.get(c)!;
      return { key: c, text: t(`${K}.${key}`, { count: n, n: nf.format(n) }), warn };
    });
}

export function changeText(item: V1HistoryImportPreviewItem, t: Tfn): string {
  switch (item.change) {
    case "watched":
      return t(`${K}.changeWatched`);
    case "position_new":
      return t(`${K}.changePositionNew`, { to: formatPosition(item.finalPositionMs) });
    case "position_replaced":
      return t(`${K}.changePositionReplaced`, {
        from: formatPosition(item.eveyPositionMs),
        to: formatPosition(item.finalPositionMs),
      });
    case "last_played":
      return t(`${K}.changeLastPlayed`);
    default:
      return t(`${K}.changePlayCount`, { from: item.eveyPlayCount ?? 0, to: item.finalPlayCount ?? 0 });
  }
}

// What the apply request carries for the included users: languages apart, the
// other ticked categories as one choice per user, only where they can write.
export function buildApplyChoices(
  users: V1HistoryImportPreviewUser[],
  excluded: Set<string>,
  checked: Record<string, Set<Category>>,
): { languageSourceUserIds: string[]; choices: V1HistoryImportUserChoice[] } {
  const languageSourceUserIds: string[] = [];
  const choices: V1HistoryImportUserChoice[] = [];
  for (const u of users) {
    const id = u.sourceUserId ?? "";
    if (!id || excluded.has(id)) continue;
    const doable = doableCategories(u);
    const on = [...(checked[id] ?? [])].filter((c) => doable.has(c));
    if (on.includes("languages")) languageSourceUserIds.push(id);
    const flags = CHOICE_CATEGORIES.filter((c) => on.includes(c));
    if (flags.length === 0) continue;
    const choice: V1HistoryImportUserChoice = { sourceUserId: id };
    for (const f of flags) choice[f] = true;
    choices.push(choice);
  }
  languageSourceUserIds.sort();
  choices.sort((a, b) => (a.sourceUserId ?? "").localeCompare(b.sourceUserId ?? ""));
  return { languageSourceUserIds, choices };
}

// Two included users ticking library access for one Evey user with different
// sets: the server refuses that apply, so it is flagged before.
function libraryConflicts(users: V1HistoryImportPreviewUser[], excluded: Set<string>, checked: Record<string, Set<Category>>): Set<string> {
  const byUser = new Map<string, { id: string; key: string }[]>();
  for (const u of users) {
    const id = u.sourceUserId ?? "";
    if (!id || excluded.has(id) || !checked[id]?.has("libraryAccess") || !u.libraryAccessChange) continue;
    const key = u.sourceAllLibraries ? "*" : [...(u.sourceLibraries ?? [])].sort().join("\n");
    const list = byUser.get(u.userId ?? "") ?? [];
    list.push({ id, key });
    byUser.set(u.userId ?? "", list);
  }
  const out = new Set<string>();
  for (const list of byUser.values()) {
    if (new Set(list.map((x) => x.key)).size > 1) for (const x of list) out.add(x.id);
  }
  return out;
}

const WARNING_BG = WARNING_TINT;

function Notice({ children, testId }: { children: ReactNode; testId?: string }) {
  return (
    <Callout live data-testid={testId}>
      {children}
    </Callout>
  );
}

function Parts({ parts, testPrefix }: { parts: Part[]; testPrefix: string }) {
  return (
    <>
      {parts.map((p, i) => (
        <Fragment key={p.key}>
          {i > 0 && ", "}
          <span
            className={p.warn ? `rounded px-1 ${WARNING_BG}` : undefined}
            data-highlight={p.warn ? "true" : undefined}
            data-testid={`${testPrefix}-${p.key}`}
          >
            {p.text}
          </span>
        </Fragment>
      ))}
    </>
  );
}

/** What an import copies and never touches; drawn once above the plugin's sources. */
export function HistoryImportScope() {
  const { t } = useTranslation();
  return (
    <Callout variant="info" data-testid="history-scope">
      <div className="grid gap-3 sm:grid-cols-2">
        <div>
          <p className="font-semibold text-[var(--text)]">{t(`${K}.copiesTitle`)}</p>
          <ul className="list-disc pl-4 mt-1 flex flex-col gap-0.5 text-[var(--text-muted)]">
            <li>{t(`${K}.copiesHistory`)}</li>
            <li>{t(`${K}.copiesOptional`)}</li>
          </ul>
        </div>
        <div>
          <p className="font-semibold text-[var(--text)]">{t(`${K}.neverTitle`)}</p>
          <ul className="list-disc pl-4 mt-1 flex flex-col gap-0.5 text-[var(--text-muted)]">
            <li>{t(`${K}.neverMetadata`)}</li>
            <li>{t(`${K}.neverUnwatch`)}</li>
            <li>{t(`${K}.neverPasswords`)}</li>
            <li>{t(`${K}.neverSource`)}</li>
          </ul>
        </div>
      </div>
    </Callout>
  );
}

type ProfileLite = { id?: string; userId?: string; name?: string; avatarPath?: string; isDefault?: boolean };

/**
 * Watch history import from one source (a granted LAN server) of a plugin
 * holding "history.import", in two steps: map each user of that server to an
 * Evey profile, simulate (nothing is written), review the result per user,
 * then apply exactly what was shown. Every call names the source, so two
 * servers of the same plugin keep their own mapping, preview and report.
 */
export function PluginHistoryImport({
  pluginId,
  sourceId,
  granted,
}: {
  pluginId: string;
  sourceId: string;
  granted: boolean;
}) {
  const { t, i18n } = useTranslation();
  const tf: Tfn = (k, o) => t(k, o ?? {}) as string;
  const queryClient = useQueryClient();
  const { lock: saveLock } = useDemoLockFor("/evey.v1.AdminPluginService/SetHistoryImportMapping");
  const { lock: simulateLock } = useDemoLockFor("/evey.v1.AdminPluginService/StartHistoryImportPreview");
  const { lock: applyLock } = useDemoLockFor("/evey.v1.AdminPluginService/ApplyHistoryImport");
  const { lock: discardLock } = useDemoLockFor("/evey.v1.AdminPluginService/DiscardHistoryImportPreview");
  const [loadRequested, setLoadRequested] = useState(false);
  const [polling, setPolling] = useState(false);
  const [choices, setChoices] = useState<Record<string, Choice>>({});
  const [excluded, setExcluded] = useState<Set<string>>(new Set());
  const [checked, setChecked] = useState<Record<string, Set<Category>>>({});
  const [refusal, setRefusal] = useState<string | null>(null);

  // A granted source can answer, so its users are read once when its section
  // opens; the button reads them again on demand.
  const listEnabled = loadRequested || granted;
  const sourceUsers = useAdminPluginServiceListHistoryImportSourceUsers(pluginId, sourceId, {
    query: { enabled: listEnabled, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false },
  });
  const { data: mapping, isLoading: mappingLoading } = useAdminPluginServiceGetHistoryImportMapping(pluginId, sourceId);
  const { data: status } = useAdminPluginServiceGetHistoryImportStatus(pluginId, sourceId, {
    query: { refetchInterval: polling ? STATUS_POLL_MS : false },
  });
  const { data: preview } = useAdminPluginServiceGetHistoryImportPreview(pluginId, sourceId);
  const { data: userData } = useUserServiceListUsers();
  const { data: profileData } = useUserServiceListAllProfiles();
  const users = userData?.users ?? [];
  const profiles: ProfileLite[] = profileData?.profiles ?? [];

  const saved = useMemo(() => mapping?.entries ?? [], [mapping]);
  const phase = status?.phase ?? "";
  const busy = BUSY_PHASES.has(phase) || !!status?.running;

  const invalidatePreview = () =>
    void queryClient.invalidateQueries({ queryKey: getAdminPluginServiceGetHistoryImportPreviewQueryKey(pluginId, sourceId) });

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
      void queryClient.invalidateQueries({ queryKey: getAdminPluginServiceGetHistoryImportPreviewQueryKey(pluginId, sourceId) });
    }
  }, [phase, statusPreviewId, shownPreviewId, pluginId, sourceId, queryClient]);

  // A new preview starts with every user included and nothing optional ticked.
  const readyId = preview?.ready ? shownPreviewId : "";
  useEffect(() => {
    setExcluded(new Set());
    setChecked({});
  }, [readyId]);

  useEffect(() => {
    if (sourceUsers.error) {
      toast.error(apiErrorMessage(sourceUsers.error as Error, t, t(`${K}.loadFailed`)));
    }
  }, [sourceUsers.error, t]);

  const save = useAdminPluginServiceSetHistoryImportMapping({
    mutation: {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: getAdminPluginServiceGetHistoryImportMappingQueryKey(pluginId, sourceId) });
        toast.success(t(`${K}.saved`));
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t(`${K}.saveFailed`))),
    },
  });
  const simulate = useAdminPluginServiceStartHistoryImportPreview({
    mutation: {
      onSuccess: (res: V1HistoryImportStatus) => {
        queryClient.setQueryData(getAdminPluginServiceGetHistoryImportStatusQueryKey(pluginId, sourceId), res);
        setRefusal(null);
        setPolling(true);
        invalidatePreview();
        toast.success(t(`${K}.simulateStarted`));
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t(`${K}.simulateFailed`))),
    },
  });
  const apply = useAdminPluginServiceApplyHistoryImport({
    mutation: {
      onSuccess: (res: V1HistoryImportStatus) => {
        queryClient.setQueryData(getAdminPluginServiceGetHistoryImportStatusQueryKey(pluginId, sourceId), res);
        setRefusal(null);
        setPolling(BUSY_PHASES.has(res.phase ?? "") || !!res.running);
        invalidatePreview();
        toast.success(t(`${K}.applied`));
      },
      onError: (err: Error) => {
        const reason = applyRefusal(err);
        if (reason) {
          setRefusal(reason);
          return;
        }
        toast.error(apiErrorMessage(err, t, t(`${K}.applyFailed`)));
      },
    },
  });
  const discard = useAdminPluginServiceDiscardHistoryImportPreview({
    mutation: {
      onSuccess: () => {
        setRefusal(null);
        invalidatePreview();
        void queryClient.invalidateQueries({ queryKey: getAdminPluginServiceGetHistoryImportStatusQueryKey(pluginId, sourceId) });
        toast.success(t(`${K}.discarded`));
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t(`${K}.discardFailed`))),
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
  const sourceAvatars: Record<string, string> = {};
  for (const u of listed) if (u.id && u.avatarDataUrl) sourceAvatars[u.id] = u.avatarDataUrl;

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
    { value: "", label: t(`${K}.doNotImport`) },
    ...users.map((u) => ({ value: u.id ?? "", label: u.username ?? u.id ?? "" })),
  ];

  const toggleCategory = (sourceUserId: string, cat: Category, on: boolean) =>
    setChecked((cur) => {
      const next = new Set(cur[sourceUserId] ?? []);
      if (on) next.add(cat);
      else next.delete(cat);
      return { ...cur, [sourceUserId]: next };
    });

  const toggleUser = (sourceUserId: string, include: boolean) =>
    setExcluded((cur) => {
      const next = new Set(cur);
      if (include) next.delete(sourceUserId);
      else next.add(sourceUserId);
      return next;
    });

  const runSimulate = () => simulate.mutate({ pluginId, sourceId, data: {} });
  const simulateDisabled = !!simulateLock.disabled || !!simulateBlocked || busy;
  const readyPreview = preview?.ready && !busy ? preview : undefined;
  const previewUsers = readyPreview?.users ?? [];
  const allExcluded = !!readyPreview && excluded.size >= previewUsers.length;
  const conflicts = libraryConflicts(previewUsers, excluded, checked);

  return (
    <div className="flex flex-col gap-4" data-testid="plugin-history-import">

      <section className="flex flex-col gap-3" aria-label={t(`${K}.mappingTitle`)}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-[var(--text)]">{t(`${K}.mappingTitle`)}</h3>
          <Button
            variant="secondary"
            onClick={() => (listEnabled ? void sourceUsers.refetch() : setLoadRequested(true))}
            loading={sourceUsers.isFetching}
            data-testid="history-load-users"
          >
            {t(sourceUsers.data ? `${K}.reloadUsers` : `${K}.loadUsers`)}
          </Button>
        </div>

        {rows.length === 0 ? (
          <p className="text-xs text-[var(--text-muted)]">
            {sourceUsers.isFetching ? <Spinner /> : t(`${K}.noUsers`)}
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm max-sm:block" data-testid="history-mapping-table">
              <thead className="max-sm:hidden">
                <tr className="text-left text-xs text-[var(--text-muted)]">
                  <th className="py-1 pr-2 font-medium">{t(`${K}.sourceUser`)}</th>
                  <th className="py-1 pr-2 font-medium">{t(`${K}.eveyUser`)}</th>
                  <th className="py-1 font-medium">{t(`${K}.profile`)}</th>
                </tr>
              </thead>
              <tbody className="max-sm:block">
                {rows.map((r) => {
                  const c = effective[r.id] ?? { name: r.name, userId: "", profileId: "" };
                  const own = profiles.filter((p) => p.userId === c.userId);
                  const src = listed.find((u) => u.id === r.id);
                  const chosenProfile = own.find((p) => p.id === c.profileId);
                  const langs = [
                    src?.audioLanguage && t(`${K}.langAudio`, { lang: languageName(src.audioLanguage, i18n.language) }),
                    src?.subtitleLanguage && t(`${K}.langSubtitles`, { lang: languageName(src.subtitleLanguage, i18n.language) }),
                    // A source's default mode says nothing: shown only when the user changed it.
                    src?.subtitleMode && !DEFAULT_SUBTITLE_MODES.has(src.subtitleMode.toLowerCase()) &&
                      t(`${K}.langMode`, { mode: src.subtitleMode }),
                  ].filter(Boolean);
                  const hasParental = !!src?.hasParentalLimit || (src?.blockedTags?.length ?? 0) > 0;
                  // Full access is the usual case: only a restriction is worth a line.
                  const hasLibraries =
                    !src?.allLibraries && ((src?.libraries?.length ?? 0) > 0 || (src?.unresolvedLibraries?.length ?? 0) > 0);
                  return (
                    <tr key={r.id} className="border-t border-[var(--border)] align-middle max-sm:block" data-testid={`history-row-${r.id}`}>
                      <td className="py-2 pr-2 text-[var(--text)] break-words min-w-[8rem] max-sm:block">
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
                            {hasParental && (
                              <span className="block text-xs text-[var(--text-muted)]" data-testid={`history-parental-${r.id}`}>
                                {t(`${K}.srcParental`, { what: parentalText(tf, src?.hasParentalLimit, src?.parentalMaxAge, src?.blockedTags) })}
                              </span>
                            )}
                            {hasLibraries && (
                              <span className="block text-xs text-[var(--text-muted)]" data-testid={`history-libraries-${r.id}`}>
                                {t(`${K}.srcLibraries`, {
                                  what: librariesText(tf, src?.allLibraries, src?.libraries, src?.unresolvedLibraries),
                                })}
                              </span>
                            )}
                          </span>
                        </div>
                        {r.gone && (
                          <span className="block text-xs text-[var(--text-muted)]">{t(`${K}.noLongerListed`)}</span>
                        )}
                      </td>
                      <td data-label={t(`${K}.eveyUser`)} className={`py-2 pr-2 min-w-[10rem] ${STACKED_CELL}`}>
                        <Select
                          aria-label={t(`${K}.eveyUser`)}
                          value={c.userId}
                          onChange={(v) => pickUser(r.id, r.name, v)}
                          options={userOptions}
                          data-testid={`history-user-${r.id}`}
                        />
                        {isSuggested(r.id) && (
                          <span className="block text-xs text-[var(--text-muted)]" data-testid={`history-suggested-${r.id}`}>
                            {t(`${K}.suggested`)}
                          </span>
                        )}
                      </td>
                      <td data-label={t(`${K}.profile`)} className={`py-2 min-w-[10rem] ${STACKED_CELL}`}>
                        <div className="flex items-center gap-2">
                          {chosenProfile && (
                            <span data-testid={`history-profile-avatar-${r.id}`} className="shrink-0">
                              <Avatar initial={initialOf(chosenProfile.name ?? "")} imageUrl={profileAvatarUrl(chosenProfile)} size={28} />
                            </span>
                          )}
                          <div className="min-w-0 flex-1">
                            <Select
                              aria-label={t(`${K}.profile`)}
                              value={c.profileId}
                              onChange={(v) => pickProfile(r.id, v)}
                              options={own.map((p) => ({ value: p.id ?? "", label: p.name ?? p.id ?? "" }))}
                              placeholder={t(`${K}.profile`)}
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
              {t(simulateBlocked === "empty" ? `${K}.simulateHintEmpty` : `${K}.simulateHintUnsaved`)}
            </span>
          )}
          <Button
            variant="secondary"
            onClick={() => save.mutate({ pluginId, sourceId, data: { entries } })}
            loading={save.isPending}
            data-testid="history-save"
            {...saveLock}
            disabled={!!saveLock.disabled || !dirty || busy}
          >
            {t(`${K}.save`)}
          </Button>
          <Button
            onClick={runSimulate}
            loading={simulate.isPending}
            data-testid="history-simulate"
            {...simulateLock}
            disabled={simulateDisabled}
          >
            {t(`${K}.simulate`)}
          </Button>
        </div>
        <p className="text-xs text-[var(--text-muted)]">{t(`${K}.simulateHint`)}</p>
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
              {t(`${K}.simulateAgain`)}
            </Button>
          </div>
        </Notice>
      )}

      {readyPreview && (
        <HistoryImportPreviewView
          preview={readyPreview}
          excluded={excluded}
          onToggle={toggleUser}
          checked={checked}
          onToggleCategory={toggleCategory}
          conflicts={conflicts}
          sourceAvatars={sourceAvatars}
          profiles={profiles}
          mappingDirty={dirty}
          footer={
            <div className="flex flex-wrap justify-end items-center gap-2">
              {allExcluded && (
                <span className="text-xs text-[var(--text-muted)]" data-testid="history-apply-hint">
                  {t(`${K}.applyHintNone`)}
                </span>
              )}
              {!allExcluded && conflicts.size > 0 && (
                <span className="text-xs text-[var(--text-muted)]" data-testid="history-apply-hint-conflict">
                  {t(`${K}.applyHintConflict`)}
                </span>
              )}
              <Button
                variant="ghost"
                onClick={() => discard.mutate({ pluginId, sourceId })}
                loading={discard.isPending}
                data-testid="history-discard"
                {...discardLock}
              >
                {t(`${K}.discard`)}
              </Button>
              <Button
                onClick={() =>
                  apply.mutate({
                    pluginId,
                    sourceId,
                    data: {
                      previewId: readyPreview.previewId ?? "",
                      excludedSourceUserIds: [...excluded].sort(),
                      // An excluded user is never sent, even when its boxes were checked.
                      ...buildApplyChoices(previewUsers, excluded, checked),
                    },
                  })
                }
                loading={apply.isPending}
                data-testid="history-apply"
                {...applyLock}
                disabled={!!applyLock.disabled || allExcluded || conflicts.size > 0}
              >
                {t(`${K}.apply`)}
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
          ? t(`${K}.applying`)
          : t(`${K}.previewing`, { done: status.usersDone ?? 0, total: status.usersTotal ?? 0 })}
      </p>
      {!applying && status.currentSourceUser && (
        <p className="text-xs text-[var(--text-muted)]">
          {t(`${K}.currentUser`, { name: status.currentSourceUser })}
        </p>
      )}
      {!applying && (
        <p className="text-xs text-[var(--text-muted)]">
          {t(`${K}.recordsReceived`, { received: status.received ?? 0 })}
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

function CategoryRow({
  id,
  cat,
  label,
  checked,
  disabled,
  onChange,
  children,
}: {
  id: string;
  cat: Category;
  label: string;
  checked: boolean;
  disabled: boolean;
  onChange: (on: boolean) => void;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-0.5 rounded bg-[var(--surface-raised)] px-2 py-1.5" data-testid={`history-cat-${cat}-${id}`}>
      <Checkbox label={label} checked={checked} disabled={disabled} onChange={onChange} data-testid={`history-apply-${cat}-${id}`} />
      <div className="pl-6 flex flex-col gap-0.5 text-xs text-[var(--text-muted)]">{children}</div>
    </div>
  );
}

function ChangesList({ id, items }: { id: string; items: V1HistoryImportPreviewItem[] }) {
  const { t, i18n } = useTranslation();
  const tf: Tfn = (k, o) => t(k, o ?? {}) as string;
  const line = (it: V1HistoryImportPreviewItem, label: string, i: number) => (
    <li
      key={`${it.mediaItemId ?? ""}-${i}`}
      className={`flex flex-wrap justify-between gap-x-3 rounded px-1.5 py-0.5 ${it.change === "position_replaced" ? WARNING_BG : ""}`}
      data-change={it.change}
    >
      <span className="text-[var(--text)] break-all">{label}</span>
      <span className="text-[var(--text-muted)]">{changeText(it, tf)}</span>
    </li>
  );
  return (
    <ul className="flex flex-col gap-0.5 mt-1 text-xs" data-testid={`history-items-${id}`}>
      {groupChanges(items).map((g, gi) =>
        g.type === "film" ? (
          line(g.item, itemLabel(g.item), gi)
        ) : (
          <li key={`series-${g.series}-${gi}`} data-testid={`history-series-${id}-${gi}`}>
            <details>
              <summary className="cursor-pointer px-1.5 py-0.5 text-[var(--text)]">
                <span className="font-medium">{g.series || t(`${K}.unknownSeries`)}</span>
                {": "}
                <Parts parts={seriesParts(g.items, tf, i18n.language)} testPrefix={`history-series-part-${id}-${gi}`} />
              </summary>
              <ul className="flex flex-col gap-0.5 pl-4">
                {g.items.map((it, i) => line(it, [episodeCode(it.season, it.episode), it.title].filter(Boolean).join(" - "), i))}
              </ul>
            </details>
          </li>
        ),
      )}
    </ul>
  );
}

function PreviewUserCard({
  user,
  included,
  onToggle,
  checked,
  onToggleCategory,
  libraryConflict,
  sourceAvatar,
  profile,
}: {
  user: V1HistoryImportPreviewUser;
  included: boolean;
  onToggle: (include: boolean) => void;
  checked: Set<Category>;
  onToggleCategory: (cat: Category, on: boolean) => void;
  libraryConflict: boolean;
  sourceAvatar?: string;
  profile?: ProfileLite;
}) {
  const { t, i18n } = useTranslation();
  const tf: Tfn = (k, o) => t(k, o ?? {}) as string;
  const none = t(`${K}.languagesNone`);
  const name = (code?: string) => (code ? languageName(code, i18n.language) : none);
  const languageParts = [
    user.sourceAudioLanguage &&
      t(`${K}.languagesDiffAudio`, { from: name(user.profileAudioLanguage), to: name(user.sourceAudioLanguage) }),
    user.sourceSubtitleLanguage &&
      t(`${K}.languagesDiffSubtitles`, { from: name(user.profileSubtitleLanguage), to: name(user.sourceSubtitleLanguage) }),
  ].filter(Boolean);
  const id = user.sourceUserId ?? "";
  const items = user.items ?? [];
  const unmatchedItems = user.unmatchedItems ?? [];
  const divergentItems = user.divergentItems ?? [];
  const doable = doableCategories(user);
  const parts = countParts(user, tf, i18n.language, true);
  const sourceName = user.sourceUserName || id;
  const userName = user.userName ?? "";
  const profileName = user.profileName ?? "";
  const showProfile = !!profileName && profileName.trim().toLowerCase() !== userName.trim().toLowerCase();
  const playlists = (user.playlists ?? []).filter((p) => !p.exists || (p.itemsNew ?? 0) > 0);
  const row = (cat: Category, label: string, body: ReactNode) =>
    doable.has(cat) && (
      <CategoryRow
        id={id}
        cat={cat}
        label={label}
        checked={checked.has(cat)}
        disabled={!included}
        onChange={(on) => onToggleCategory(cat, on)}
      >
        {body}
      </CategoryRow>
    );
  const counters: [string, string, number | undefined, boolean?][] = [
    ["received", "countReceived", user.received],
    ["matched", "countMatched", user.matched],
    ["watched", "countNewlyWatched", user.newlyWatched],
    ["already", "countAlreadyWatched", user.alreadyWatched],
    ["posnew", "countPositionsNew", user.positionsNew],
    ["replaced", "countPositionsReplaced", user.positionsReplaced, true],
    ["kept", "countPositionsKept", user.positionsKept],
    ["plays", "countPlayCounts", user.playCountsRaised],
    ["lastplayed", "countLastPlayed", user.lastPlayedUpdated],
    ["unmatched", "unmatched", user.unmatched],
    ["ignored", "ignored", user.ignored],
  ];
  return (
    <div
      className={`flex flex-col gap-2 rounded border border-[var(--border)] px-3 py-2 ${included ? "" : "opacity-60"}`}
      data-testid={`history-preview-user-${id}`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-sm text-[var(--text)] min-w-0" data-testid={`history-user-header-${id}`}>
          <Avatar initial={initialOf(sourceName)} imageUrl={sourceAvatar || null} size={24} />
          <span className="font-semibold break-all">{sourceName}</span>
          <span className="text-[var(--text-muted)]" aria-hidden="true">-&gt;</span>
          <Avatar initial={initialOf(profileName || userName)} imageUrl={profileAvatarUrl(profile)} size={24} />
          <span className="break-all">
            {userName}
            {showProfile && <span className="text-[var(--text-muted)]"> ({profileName})</span>}
          </span>
          {!included && <span className="text-xs text-[var(--text-muted)]">({t(`${K}.excluded`)})</span>}
        </div>
        <Checkbox label={t(`${K}.include`)} checked={included} onChange={onToggle} data-testid={`history-include-${id}`} />
      </div>

      <p className="text-sm text-[var(--text)]" data-testid={`history-user-summary-${id}`}>
        {parts.length === 0 ? (
          t(`${K}.userNothing`)
        ) : (
          <>
            <Parts parts={parts} testPrefix={`history-part-${id}`} />.
          </>
        )}
      </p>

      {doable.size > 0 && (
        <div className="flex flex-col gap-1.5" data-testid={`history-options-${id}`}>
          <p className="text-xs text-[var(--text-muted)]">{t(`${K}.optionsTitle`)}</p>
          {row("languages", t(`${K}.languagesLabel`), <span>{languageParts.join(", ")}</span>)}
          {row(
            "favorites",
            t(`${K}.catFavorites`),
            <span>{t(`${K}.favoritesDetail`, { new: user.favoritesNew ?? 0, present: user.favoritesPresent ?? 0 })}</span>,
          )}
          {row(
            "ratings",
            t(`${K}.catRatings`),
            <span>{t(`${K}.ratingsDetail`, { new: user.ratingsNew ?? 0, kept: user.ratingsKept ?? 0 })}</span>,
          )}
          {row(
            "playlists",
            t(`${K}.catPlaylists`),
            <ul className="flex flex-col gap-0.5" data-testid={`history-playlists-${id}`}>
              {playlists.map((p, i) => (
                <li key={`${p.name ?? ""}-${i}`}>
                  {t(`${K}.playlistLine`, {
                    name: p.name ?? "",
                    state: p.exists ? t(`${K}.playlistCompleted`, { count: p.itemsNew ?? 0 }) : t(`${K}.playlistNew`),
                    matched: p.itemsMatched ?? 0,
                    total: p.itemsTotal ?? 0,
                  })}
                </li>
              ))}
            </ul>,
          )}
          {row(
            "avatar",
            t(`${K}.catAvatar`),
            <span>{t(user.profileHasAvatar ? `${K}.avatarReplace` : `${K}.avatarSet`)}</span>,
          )}
          {row(
            "parental",
            t(`${K}.catParental`),
            <>
              <span>
                {t(`${K}.fromTo`, {
                  from: parentalText(tf, user.profileHasParentalLimit, user.profileParentalMaxAge, user.profileBlockedTags),
                  to: parentalText(tf, user.sourceHasParentalLimit, user.sourceParentalMaxAge, user.sourceBlockedTags),
                })}
              </span>
              {!user.profileParentalEffective && (
                <span className="text-[var(--text)]" data-testid={`history-parental-noeffect-${id}`}>
                  {t(`${K}.parentalNoEffect`)}
                </span>
              )}
            </>,
          )}
          {row(
            "libraryAccess",
            t(`${K}.catLibraries`),
            <>
              <span>
                {t(`${K}.fromTo`, {
                  from: librariesText(tf, user.userAllLibraries, user.userLibraries),
                  to: librariesText(tf, user.sourceAllLibraries, user.sourceLibraries, user.unresolvedLibraries),
                })}
              </span>
              <span className="text-[var(--text)]" data-testid={`history-libraries-userwide-${id}`}>
                {t(`${K}.librariesUserWide`, { user: userName })}
              </span>
              {libraryConflict && (
                <Notice testId={`history-libraries-conflict-${id}`}>{t(`${K}.librariesConflict`, { user: userName })}</Notice>
              )}
            </>,
          )}
        </div>
      )}

      <details data-testid={`history-details-${id}`}>
        <summary className="cursor-pointer text-xs text-[var(--text-muted)]">{t(`${K}.detailsTitle`)}</summary>
        <div className="flex flex-col gap-2 mt-1">
          <div className="grid gap-1.5 grid-cols-2 sm:grid-cols-4">
            {counters
              .filter(([, , v]) => (v ?? 0) > 0)
              .map(([key, label, v, warn]) => (
                <Count key={key} label={t(`${K}.${label}`)} value={v} testId={`history-count-${key}-${id}`} highlight={warn} />
              ))}
          </div>
          <p className="text-xs text-[var(--text-muted)]" data-testid={`history-match-methods-${id}`}>
            {t(`${K}.matchMethods`, {
              file: user.matchedByFile ?? 0,
              ids: user.matchedByIds ?? 0,
              title: user.matchedByTitle ?? 0,
            })}
          </p>
          {divergentItems.length > 0 && (
            <div className="text-xs">
              <p className="text-[var(--text-muted)]">
                {t(`${K}.divergentList`, { shown: divergentItems.length, total: user.divergentIds ?? divergentItems.length })}
              </p>
              <p className="text-[var(--text-muted)] mt-0.5">{t(`${K}.divergentHelp`)}</p>
              <ul className="flex flex-col gap-0.5 mt-1" data-testid={`history-divergent-${id}`}>
                {divergentItems.map((d, i) => (
                  <li key={`${d.mediaItemId ?? ""}-${i}`} className="px-1.5 py-0.5 text-[var(--text)] break-words">
                    {t(`${K}.divergentLine`, {
                      label: itemLabel(d),
                      title: d.sourceTitle ?? "",
                      ids: idsLabel(d.sourceIds),
                      evey: idsLabel(d.eveyIds),
                    })}
                  </li>
                ))}
              </ul>
              {user.divergentTruncated && <p className="text-[var(--text-muted)] mt-1">{t(`${K}.truncated`)}</p>}
            </div>
          )}
          {unmatchedItems.length > 0 && (
            <div className="text-xs">
              <p className="text-[var(--text-muted)]">
                {t(`${K}.unmatchedList`, { shown: unmatchedItems.length, total: user.unmatched ?? unmatchedItems.length })}
              </p>
              <ul className="list-disc pl-5 mt-1" data-testid={`history-unmatched-${id}`}>
                {unmatchedItems.map((u, i) => <li key={i}>{unmatchedLabel(u)}</li>)}
              </ul>
            </div>
          )}
        </div>
      </details>

      {items.length > 0 && (
        <details data-testid={`history-changes-${id}`}>
          <summary className="cursor-pointer text-xs text-[var(--text-muted)]">
            {t(`${K}.itemsList`, { shown: items.length, total: user.changes ?? items.length })}
          </summary>
          <ChangesList id={id} items={items} />
          {user.itemsTruncated && <p className="text-xs text-[var(--text-muted)] mt-1">{t(`${K}.truncated`)}</p>}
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
          <p className="font-semibold text-[var(--text-muted)]">{t(`${K}.skippedUsers`)}</p>
          <ul className="list-disc pl-5 mt-1" data-testid={`${testPrefix}-skipped`}>
            {skipped.map((s) => (
              <li key={s.sourceUserId ?? s.sourceUserName}>
                {t(`${K}.skippedUser`, { name: s.sourceUserName || s.sourceUserId || "", records: s.records ?? 0 })}
              </li>
            ))}
          </ul>
        </div>
      )}
      {errors.length > 0 && (
        <div className="text-xs" role="alert">
          <p className="font-semibold text-[var(--color-danger)]">{t(`${K}.errors`)}</p>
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
  checked,
  onToggleCategory,
  conflicts,
  sourceAvatars,
  profiles,
  mappingDirty,
  footer,
}: {
  preview: V1HistoryImportPreview;
  excluded: Set<string>;
  onToggle: (sourceUserId: string, include: boolean) => void;
  checked: Record<string, Set<Category>>;
  onToggleCategory: (sourceUserId: string, cat: Category, on: boolean) => void;
  conflicts: Set<string>;
  sourceAvatars: Record<string, string>;
  profiles: ProfileLite[];
  mappingDirty: boolean;
  footer: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const tf: Tfn = (k, o) => t(k, o ?? {}) as string;
  const users = preview.users ?? [];
  const included = users.filter((u) => !excluded.has(u.sourceUserId ?? ""));
  const totals = countParts(sumCounts(included), tf, i18n.language, false);
  const who = t(`${K}.summaryUsers`, { count: included.length, n: new Intl.NumberFormat(i18n.language).format(included.length) });
  const expires = preview.expiresAt ? new Date(preview.expiresAt) : null;
  const expired = !!expires && expires.getTime() <= Date.now();
  return (
    <section className="flex flex-col gap-3 border-t border-[var(--border)] pt-3" data-testid="history-preview">
      <h3 className="text-sm font-semibold text-[var(--text)]">{t(`${K}.preview`)}</h3>
      <p className="text-sm text-[var(--text)]" data-testid="history-preview-totals">
        {included.length === 0 ? (
          t(`${K}.summaryNoUser`)
        ) : totals.length === 0 ? (
          t(`${K}.summaryNothing`, { who })
        ) : (
          <>
            {t(`${K}.summaryLead`, { who })} <Parts parts={totals} testPrefix="history-total" />
            {t(`${K}.summaryTail`)}
          </>
        )}
      </p>
      {expires && !expired && (
        <p className="text-xs text-[var(--text-muted)]" data-testid="history-preview-expires">
          {t(`${K}.previewExpires`, { when: expires.toLocaleTimeString(uiLocale()) })}
        </p>
      )}
      {expired && <Notice testId="history-preview-expired">{t(`${K}.previewExpired`)}</Notice>}
      {mappingDirty && <Notice testId="history-preview-mapping-dirty">{t(`${K}.previewMappingEdited`)}</Notice>}
      <div className="flex flex-col gap-2">
        {users.map((u) => {
          const id = u.sourceUserId ?? "";
          return (
            <PreviewUserCard
              key={id}
              user={u}
              included={!excluded.has(id)}
              onToggle={(include) => onToggle(id, include)}
              checked={checked[id] ?? new Set()}
              onToggleCategory={(cat, on) => onToggleCategory(id, cat, on)}
              libraryConflict={conflicts.has(id)}
              sourceAvatar={sourceAvatars[id]}
              profile={profiles.find((p) => p.id === u.profileId)}
            />
          );
        })}
      </div>
      <SkippedAndErrors skipped={preview.skippedUsers ?? []} errors={preview.errors ?? []} testPrefix="history-preview" />
      {footer}
    </section>
  );
}

function HistoryImportReport({ status }: { status?: V1HistoryImportStatus }) {
  const { t, i18n } = useTranslation();
  const tf: Tfn = (k, o) => t(k, o ?? {}) as string;
  // Only an applied import has a report to show; before any, nothing.
  if (!status || status.neverRun || status.phase !== "applied") return null;
  const nf = new Intl.NumberFormat(i18n.language);
  const users = status.appliedUsers ?? [];
  const unmatchedItems = status.unmatchedItems ?? [];
  const when = status.finishedAt
    ? new Date(status.finishedAt).toLocaleString(i18n.language, { dateStyle: "long", timeStyle: "short" })
    : "";
  const by = status.appliedByName ?? "";
  const headline = by ? t(`${K}.appliedHeadlineBy`, { when, name: by }) : t(`${K}.appliedHeadline`, { when });
  const received = status.received ?? 0;
  const upToDate = users.reduce((n, u) => n + (u.upToDate ?? 0), 0);
  const ignored = status.ignored ?? 0;
  // A report stored before the per-user lines existed only has the counters.
  const totals = users.length > 0
    ? t(ignored > 0 ? `${K}.appliedReceivedIgnored` : `${K}.appliedReceived`, {
        count: received, received: nf.format(received), written: nf.format(status.written ?? 0),
        upToDate: nf.format(upToDate), unmatched: nf.format(status.unmatched ?? 0), ignored: nf.format(ignored),
      })
    : t(`${K}.appliedReceivedOld`, {
        count: received, received: nf.format(received), matched: nf.format(status.imported ?? 0),
        unmatched: nf.format(status.unmatched ?? 0),
      });
  return (
    <section className="flex flex-col gap-2 border-t border-[var(--border)] pt-3 text-sm" data-testid="history-report">
      <p className="flex items-center gap-2 font-semibold text-[var(--text)]" data-testid="history-applied-headline">
        <CircleCheck size={18} className="shrink-0 text-[var(--color-success)]" aria-hidden="true" />
        {headline}
      </p>
      {users.length > 0 && (
        <ul className="flex flex-col gap-1" data-testid="history-applied-users">
          {users.map((u, i) => {
            const parts = appliedParts(u, tf, i18n.language);
            const source = u.sourceUserName ?? "";
            const userName = u.userName ?? "";
            const profileName = u.profileName ?? "";
            const showProfile = !!profileName && !!userName && profileName.trim().toLowerCase() !== userName.trim().toLowerCase();
            const who = `${source} -> ${userName || profileName}${showProfile ? ` (${profileName})` : ""}`;
            return (
              <li key={i} className="text-[var(--text)] break-words" data-testid={`history-applied-user-${i}`}>
                {t(`${K}.summaryLead`, { who })}{" "}
                {parts.length === 0 ? (
                  t(`${K}.appliedUserNothing`)
                ) : (
                  <>
                    <Parts parts={parts} testPrefix={`history-applied-${i}`} />
                    {t(`${K}.appliedUserTail`)}
                  </>
                )}
              </li>
            );
          })}
        </ul>
      )}
      <p className="text-[var(--text)]" data-testid="history-applied-unwatched">{t(`${K}.appliedNothingUnwatched`)}</p>
      <p className="text-xs text-[var(--text-muted)]" data-testid="history-applied-totals">{totals}</p>
      {unmatchedItems.length > 0 && (
        <details>
          <summary className="cursor-pointer text-xs text-[var(--text-muted)]">
            {t(`${K}.unmatchedList`, { shown: unmatchedItems.length, total: status.unmatched ?? unmatchedItems.length })}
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
    </section>
  );
}
