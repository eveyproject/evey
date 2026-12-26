import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Copy, Server, ShieldCheck, Tv, WandSparkles, type LucideIcon } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  useAdminPluginServiceProbePluginLanDestination,
  useAdminPluginServiceSetPluginLanDestination,
  useAdminPluginServiceSetPluginLanDestination2,
  getAdminPluginServiceListPluginLanDestinationsQueryKey,
  apiErrorMessage,
} from "@evey/api";
import type { V1PluginLanDestination, V1PluginLanDestinationProbe } from "@evey/api";
import { toast } from "@evey/store";
import { Button } from "@/components/ui/Button";
import { Input } from "@/components/ui/Input";
import { Select } from "@/components/ui/Select";
import { Badge } from "@/components/ui/Badge";
import { Checkbox } from "@/components/ui/Checkbox";
import { Callout } from "@/components/ui/Callout";
import { Modal } from "@/components/ui/Modal";
import { useDemoLockFor } from "@/hooks/useDemoMode";
import { uiLocale } from "@/utils/uiLocale";

const NAME_SUGGESTIONS = ["Authorization", "X-Api-Key", "X-Plex-Token", "ApiKey"];

const KEY_PLACEHOLDER = "{key}";
const MAX_TEMPLATE_LEN = 256;
export const MAX_LABEL_LEN = 80;

/**
 * Ready-made inject settings; "custom" leaves every field to the admin.
 * jellyfinQuery is chosen by hand only, for a proxy that drops the
 * Authorization header: nothing ever switches to it on its own.
 */
export const LAN_PRESETS = {
  jellyfin: { mode: "header", name: "Authorization", template: `MediaBrowser Token="${KEY_PLACEHOLDER}"` },
  jellyfinQuery: { mode: "query", name: "ApiKey", template: KEY_PLACEHOLDER },
  plex: { mode: "query", name: "X-Plex-Token", template: KEY_PLACEHOLDER },
} as const;
type Preset = keyof typeof LAN_PRESETS | "custom";

const PRESET_KEYS: Record<Preset, string> = {
  jellyfin: "admin.plugin.lan.presetJellyfin",
  jellyfinQuery: "admin.plugin.lan.presetJellyfinQuery",
  plex: "admin.plugin.lan.presetPlex",
  custom: "admin.plugin.lan.presetCustom",
};

/** The preset the stored settings match, "custom" otherwise. */
export function presetOf(mode: string, name: string, template: string): Preset {
  for (const [id, p] of Object.entries(LAN_PRESETS)) {
    if (p.mode === mode && p.name.toLowerCase() === name.toLowerCase() && p.template === (template || KEY_PLACEHOLDER)) {
      return id as Preset;
    }
  }
  return "custom";
}

/** Mirrors the server: {key} exactly once, printable ASCII, bounded. */
export function validTemplate(template: string): boolean {
  const tpl = template.trim();
  if (tpl === "") return true;
  return (
    tpl.length <= MAX_TEMPLATE_LEN &&
    tpl.split(KEY_PLACEHOLDER).length === 2 &&
    /^[\x20-\x7e]+$/.test(tpl)
  );
}

/**
 * What the server is, told to the plugin; "" lets the plugin find out. The
 * key preset each one selects is only a starting point the admin may change.
 */
export const SERVER_KINDS: { value: string; labelKey: string; hintKey: string; preset?: keyof typeof LAN_PRESETS }[] = [
  { value: "", labelKey: "admin.plugin.lan.serverKindAuto", hintKey: "admin.plugin.lan.serverKindAutoHint" },
  { value: "jellyfin", labelKey: "admin.plugin.lan.serverKindJellyfin", hintKey: "admin.plugin.lan.serverKindJellyfinHint", preset: "jellyfin" },
  { value: "plex", labelKey: "admin.plugin.lan.serverKindPlex", hintKey: "admin.plugin.lan.serverKindPlexHint", preset: "plex" },
];

const KIND_ICONS: Record<string, LucideIcon> = { "": WandSparkles, jellyfin: Server, plex: Tv };

/** The icon of a server kind, on the type cards and the source card badge. */
export function serverKindIcon(kind: string | undefined): LucideIcon {
  return KIND_ICONS[kind ?? ""] ?? Server;
}

/** The card subtitle's name for a server kind; an unknown kind is shown as stored. */
export function serverKindLabel(kind: string | undefined, t: (k: string) => string): string {
  if (!kind) return t("admin.plugin.lan.serverKindDetected");
  const known = SERVER_KINDS.find((k) => k.value === kind);
  return known ? t(known.labelKey) : kind;
}

/** Null when the label can be stored, else the i18n key of the reason. */
export function labelProblem(label: string, otherLabels: string[]): string | null {
  const l = label.trim();
  if (l === "" || l.length > MAX_LABEL_LEN) return "admin.plugin.lan.labelRequired";
  if (otherLabels.some((o) => o.trim().toLowerCase() === l.toLowerCase())) return "admin.plugin.lan.labelTaken";
  return null;
}

const MODE_KEYS: Record<string, string> = {
  none: "admin.plugin.lan.injectModeNone",
  header: "admin.plugin.lan.injectModeHeader",
  query: "admin.plugin.lan.injectModeQuery",
};

/** Hex SHA-256 in groups of four, upper case, easier to compare by eye. */
export function groupFingerprint(hex?: string): string {
  return (hex ?? "").toUpperCase().replace(/[^0-9A-F]/g, "").match(/.{1,4}/g)?.join(" ") ?? "";
}

export function destinationUrl(d: V1PluginLanDestination): string {
  return `${d.scheme}://${d.host}:${d.port}${d.basePath ?? ""}`;
}

const DEFAULT_PORTS: Record<string, number> = { https: 443, http: 80 };

/** The address as people write it: the scheme's default port is left out. */
export function displayUrl(d: V1PluginLanDestination): string {
  const port = d.port && d.port !== DEFAULT_PORTS[d.scheme ?? ""] ? `:${d.port}` : "";
  return `${d.scheme}://${d.host}${port}${d.basePath ?? ""}`;
}

const PRESET_SUMMARY_KEYS: Record<keyof typeof LAN_PRESETS, string> = {
  jellyfin: "admin.plugin.lan.keyJellyfin",
  jellyfinQuery: "admin.plugin.lan.keyJellyfinQuery",
  plex: "admin.plugin.lan.keyPlex",
};

/** How the stored key travels, in plain words: never the raw value template. */
export function keySummary(d: V1PluginLanDestination, t: (k: string, o?: Record<string, string>) => string): string {
  const mode = d.injectMode || "none";
  if (mode === "none") return t("admin.plugin.lan.keyNone");
  const preset = presetOf(mode, d.injectName ?? "", d.injectValueTemplate ?? "");
  if (preset !== "custom") return t(PRESET_SUMMARY_KEYS[preset]);
  const name = d.injectName ?? "";
  return t(mode === "query" ? "admin.plugin.lan.keyInQuery" : "admin.plugin.lan.keyInHeader", { name });
}

function Row({ label, children, testId }: { label: string; children: ReactNode; testId?: string }) {
  return (
    <div className="flex flex-wrap gap-x-2 text-sm" data-testid={testId}>
      <span className="text-[var(--text-muted)]">{label}:</span>
      <span className="text-[var(--text)] break-all">{children}</span>
    </div>
  );
}

/** One term and its value of the granted summary's definition list. */
function Item({ term, children, testId }: { term: string; children: ReactNode; testId?: string }) {
  return (
    <div className="contents" data-testid={testId}>
      <dt className="text-[var(--text-muted)]">{term}</dt>
      <dd className="mb-2 min-w-0 text-[var(--text)] break-words sm:mb-0">{children}</dd>
    </div>
  );
}

/** The pinned certificate: hidden behind a toggle, copyable once shown. */
function Certificate({ sha256 }: { sha256: string }) {
  const { t } = useTranslation();
  const [shown, setShown] = useState(false);
  const fpId = useId();
  const grouped = groupFingerprint(sha256);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(grouped);
      toast.success(t("common.copied"));
    } catch {
      toast.error(t("common.clipboardFailed"));
    }
  };
  return (
    <div className="flex flex-col gap-1.5">
      <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span className="inline-flex items-center gap-1.5">
          <ShieldCheck size={14} className="text-[var(--badge-success-text,#6ee7b7)]" aria-hidden="true" />
          {t("admin.plugin.lan.certVerified")}
        </span>
        <button
          type="button"
          className="text-xs text-[var(--accent)] underline-offset-2 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)] rounded-sm"
          aria-expanded={shown}
          aria-controls={fpId}
          onClick={() => setShown((v) => !v)}
          data-testid="lan-summary-cert-toggle"
        >
          {t(shown ? "admin.plugin.lan.hideFingerprint" : "admin.plugin.lan.showFingerprint")}
        </button>
      </span>
      {shown && (
        <span id={fpId} className="flex items-start gap-2" data-testid="lan-summary-fingerprint">
          <span className="font-mono text-xs leading-relaxed break-all text-[var(--text-muted)]">{grouped}</span>
          <button
            type="button"
            onClick={() => void copy()}
            className="shrink-0 rounded-sm p-1 text-[var(--text-muted)] hover:bg-[var(--surface-raised)] hover:text-[var(--text)] focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)]"
            aria-label={t("common.copy")}
            title={t("common.copy")}
            data-testid="lan-summary-fingerprint-copy"
          >
            <Copy size={14} aria-hidden="true" />
          </button>
        </span>
      )}
    </div>
  );
}

const FIELD = "h-10 sm:text-sm";

function Hint({ children, id, testId }: { children: ReactNode; id?: string; testId?: string }) {
  return <p id={id} className="text-xs text-[var(--text-muted)]" data-testid={testId}>{children}</p>;
}

function Section({ title, first, children, testId }: { title: string; first?: boolean; children: ReactNode; testId?: string }) {
  const id = useId();
  return (
    <section
      aria-labelledby={id}
      className={`flex flex-col gap-3 ${first ? "" : "border-t border-[var(--border)] pt-4"}`}
      data-testid={testId}
    >
      <h4 id={id} className="text-xs font-semibold uppercase tracking-wide text-[var(--text-muted)]">{title}</h4>
      {children}
    </section>
  );
}

interface KindChoice {
  value: string;
  label: string;
  hint: string;
}

/**
 * The server types as cards, one picked: the ARIA radio group pattern (one
 * tab stop on the checked card, arrows move and pick, Home/End jump).
 */
function KindCards({
  options,
  value,
  onChange,
  labelledBy,
  describedBy,
}: {
  options: KindChoice[];
  value: string;
  onChange: (value: string) => void;
  labelledBy: string;
  describedBy: string;
}) {
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const checkedIndex = options.findIndex((o) => o.value === value);
  const tabStop = checkedIndex >= 0 ? checkedIndex : 0;
  const pick = (i: number) => {
    if (options[i].value !== value) onChange(options[i].value);
  };
  const move = (e: KeyboardEvent<HTMLButtonElement>, from: number) => {
    const n = options.length;
    let next: number | undefined;
    if (e.key === "ArrowRight" || e.key === "ArrowDown") next = (from + 1) % n;
    else if (e.key === "ArrowLeft" || e.key === "ArrowUp") next = (from - 1 + n) % n;
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = n - 1;
    if (next === undefined) return;
    e.preventDefault();
    refs.current[next]?.focus();
    pick(next);
  };
  return (
    <div
      role="radiogroup"
      aria-labelledby={labelledBy}
      aria-describedby={describedBy}
      className="grid gap-2 sm:grid-cols-3 phone-land:grid-cols-2"
      data-testid="lan-server-kind"
    >
      {options.map((o, i) => {
        const checked = o.value === value;
        const Icon = serverKindIcon(o.value);
        return (
          <button
            key={o.value || "auto"}
            ref={(el) => {
              refs.current[i] = el;
            }}
            type="button"
            role="radio"
            aria-checked={checked}
            tabIndex={i === tabStop ? 0 : -1}
            onClick={() => pick(i)}
            onKeyDown={(e) => move(e, i)}
            data-testid={`lan-server-kind-${o.value || "auto"}`}
            className={`flex min-w-0 items-start gap-3 rounded-[var(--radius-md)] border px-3 py-2.5 text-left transition-colors-fast focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)] ${
              checked
                ? "border-[var(--accent)] bg-[var(--accent-subtle)]"
                : "cursor-pointer border-[var(--border)] hover:bg-[var(--surface-hover)]"
            }`}
          >
            <span
              className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--radius-sm)] ${
                checked ? "bg-[var(--accent)] text-[var(--filter-active-text)]" : "bg-[var(--surface-raised)] text-[var(--text-muted)]"
              }`}
              aria-hidden="true"
            >
              <Icon size={16} />
            </span>
            <span className="min-w-0">
              <span className="block text-sm font-medium text-[var(--text)]">{o.label}</span>
              {o.hint && <span className="block text-xs text-[var(--text-muted)]">{o.hint}</span>}
            </span>
          </button>
        );
      })}
    </div>
  );
}

/**
 * One source of a plugin holding "network.lan": a server of the admin's
 * network, with its own label, kind and key. Without `source` it is the form
 * that adds a new one. The key is written here and never read back.
 */
export function PluginLanDestination({
  pluginId,
  source,
  otherLabels = [],
  onClose,
  actionsSlot,
}: {
  pluginId: string;
  source?: V1PluginLanDestination;
  otherLabels?: string[];
  onClose?: () => void;
  /** Where the Change and Revoke buttons go, the source card's header; inline above the summary without one. */
  actionsSlot?: HTMLElement | null;
}) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const { lock: probeLock } = useDemoLockFor("/evey.v1.AdminPluginService/ProbePluginLanDestination");
  const { lock: setLock } = useDemoLockFor("/evey.v1.AdminPluginService/SetPluginLanDestination");
  const data: V1PluginLanDestination = source ?? {};
  const sourceId = source?.sourceId ?? "";
  const uid = useId();
  const labelId = `lan-label-${uid}`;
  const urlId = `lan-url-${uid}`;
  const kindLabelId = `lan-kind-label-${uid}`;
  const kindHintId = `lan-kind-hint-${uid}`;
  const urlHintId = `lan-url-hint-${uid}`;
  const [editing, setEditing] = useState(false);
  const [label, setLabel] = useState("");
  // The name's error waits for a submit attempt or for the field left empty.
  const [labelTouched, setLabelTouched] = useState(false);
  const [attempted, setAttempted] = useState(false);
  const [kind, setKind] = useState("");
  const [url, setUrl] = useState("");
  const [mode, setMode] = useState("none");
  const [name, setName] = useState("");
  const [template, setTemplate] = useState(KEY_PLACEHOLDER);
  const [preset, setPreset] = useState<Preset>("custom");
  const [secret, setSecret] = useState("");
  const [probe, setProbe] = useState<V1PluginLanDestinationProbe | null>(null);
  const [probedUrl, setProbedUrl] = useState("");
  const [ipConfirmed, setIpConfirmed] = useState(false);
  const [certConfirmed, setCertConfirmed] = useState(false);
  const [confirmRevoke, setConfirmRevoke] = useState(false);

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: getAdminPluginServiceListPluginLanDestinationsQueryKey(pluginId) });

  const resetProbe = () => {
    setProbe(null);
    setProbedUrl("");
    setIpConfirmed(false);
    setCertConfirmed(false);
  };

  const probeMut = useAdminPluginServiceProbePluginLanDestination({
    mutation: {
      onSuccess: (res, vars) => {
        setProbe(res);
        setProbedUrl(vars.data.url ?? "");
        setIpConfirmed(false);
        setCertConfirmed(false);
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t("admin.plugin.lan.checkFailed"))),
    },
  });
  const done = (msgKey: string) => {
    invalidate();
    setEditing(false);
    setSecret("");
    resetProbe();
    setConfirmRevoke(false);
    setLabelTouched(false);
    setAttempted(false);
    toast.success(t(msgKey));
    onClose?.();
  };
  // PUT changes or revokes this source; POST adds a new one.
  const setMut = useAdminPluginServiceSetPluginLanDestination({
    mutation: {
      onSuccess: (_res, vars) => done(vars.data.revoke ? "admin.plugin.lan.revoked" : "admin.plugin.lan.granted"),
      onError: (err: Error, vars) =>
        toast.error(apiErrorMessage(err, t, t(vars.data.revoke ? "admin.plugin.lan.revokeFailed" : "admin.plugin.lan.grantFailed"))),
    },
  });
  const addMut = useAdminPluginServiceSetPluginLanDestination2({
    mutation: {
      onSuccess: () => done("admin.plugin.lan.added"),
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t("admin.plugin.lan.grantFailed"))),
    },
  });

  const granted = !!source;
  const showForm = !granted || editing;

  const startChange = () => {
    setLabel(data.label ?? "");
    setKind(data.serverKind ?? "");
    setUrl(destinationUrl(data));
    setMode(data.injectMode || "none");
    setName(data.injectName ?? "");
    setTemplate(data.injectValueTemplate || KEY_PLACEHOLDER);
    setPreset(presetOf(data.injectMode || "none", data.injectName ?? "", data.injectValueTemplate ?? ""));
    setSecret("");
    resetProbe();
    setLabelTouched(false);
    setAttempted(false);
    setEditing(true);
  };

  const fresh = !!probe && probedUrl === url.trim();
  const reachable = fresh && !!probe?.reachable;
  const https = reachable && !probe?.plainHttp;
  // The stored key survives only when the destination is the same one.
  const sameDestination =
    granted && fresh && !!data.hasSecret && !data.secretNeedsReentry &&
    probe?.scheme === data.scheme && probe?.host === data.host && probe?.port === data.port &&
    (probe?.basePath ?? "") === (data.basePath ?? "") &&
    (probe?.resolvedIp ?? "") === (data.pinnedIp ?? "");
  const templateOk = mode === "none" || validTemplate(template);
  const keyOk = mode === "none" || (!!name.trim() && templateOk && (!!secret || sameDestination));

  const choosePreset = (next: Preset) => {
    setPreset(next);
    if (next === "custom") return;
    const p = LAN_PRESETS[next];
    setMode(p.mode);
    setName(p.name);
    setTemplate(p.template);
  };
  const chooseKind = (next: string) => {
    setKind(next);
    const preselect = SERVER_KINDS.find((k) => k.value === next)?.preset;
    if (preselect) choosePreset(preselect);
  };
  const labelError = labelProblem(label, otherLabels);
  const labelErrorShown = !!labelError && (!!label.trim() || labelTouched || attempted);
  const confirmed = ipConfirmed && (!https || certConfirmed);
  // Everything but the name: an empty name is reported under its field on the first click.
  const ready = reachable && confirmed && keyOk && (!https || !!probe?.certSha256);
  const canGrant = ready && !labelError;

  const grant = () => {
    if (!probe || !canGrant) return;
    const body = {
      label: label.trim(),
      serverKind: kind,
      url: url.trim(),
      injectMode: mode,
      injectName: mode === "none" ? "" : name.trim(),
      injectValueTemplate: mode === "none" ? "" : template.trim() || KEY_PLACEHOLDER,
      secret: mode === "none" ? "" : secret,
      confirmedIp: probe.resolvedIp ?? "",
      confirmedCertSha256: https ? probe.certSha256 ?? "" : "",
    };
    if (granted) setMut.mutate({ pluginId, sourceId, data: body });
    else addMut.mutate({ pluginId, data: body });
  };
  const submit = () => {
    if (labelError) {
      setAttempted(true);
      document.getElementById(labelId)?.focus();
      return;
    }
    grant();
  };
  const kindOptions: KindChoice[] = SERVER_KINDS.map((k) => ({ value: k.value, label: t(k.labelKey), hint: t(k.hintKey) }));
  // A kind some other client stored stays selectable instead of reading as "auto".
  if (kind && !SERVER_KINDS.some((k) => k.value === kind)) kindOptions.push({ value: kind, label: kind, hint: "" });

  return (
    <div className="flex flex-col gap-3" data-testid="plugin-lan-destination">
      {granted && data.addressChanged && (
        <Callout live data-testid="lan-address-changed">
          {t("admin.plugin.lan.addressChanged", { ip: data.currentIp ?? "", pinned: data.pinnedIp ?? "" })}
        </Callout>
      )}

      {granted && data.secretNeedsReentry && (
        <Callout live data-testid="lan-secret-reentry">{t("admin.plugin.lan.secretNeedsReentry")}</Callout>
      )}

      {granted && !editing && (() => {
        const actions = (
          <div className="flex shrink-0 items-center gap-2" data-testid="lan-actions">
            <Button
              variant="secondary"
              size="sm"
              className="border border-[var(--border)]"
              onClick={startChange}
              data-testid="lan-change"
              {...setLock}
            >
              {t("admin.plugin.lan.change")}
            </Button>
            <Button variant="danger-quiet" size="sm" onClick={() => setConfirmRevoke(true)} data-testid="lan-revoke" {...setLock}>
              {t("admin.plugin.lan.revoke")}
            </Button>
          </div>
        );
        const keyed = !!data.injectMode && data.injectMode !== "none";
        const grantedAt = data.grantedAt ? new Date(data.grantedAt) : null;
        return (
          <>
            {actionsSlot ? createPortal(actions, actionsSlot) : <div className="flex justify-end">{actions}</div>}
            <div className="flex w-full max-w-[720px] flex-col gap-3" data-testid="lan-summary">
              <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_minmax(0,1fr)]">
                <Item term={t("admin.plugin.lan.summaryAddress")} testId="lan-summary-url">
                  <span className="font-mono break-all">{displayUrl(data)}</span>
                </Item>
                <Item term={t("admin.plugin.lan.summaryVerifiedIp")} testId="lan-summary-ip">
                  {data.dynamicResolution ? t("admin.plugin.lan.summaryDynamic") : <span className="font-mono">{data.pinnedIp}</span>}
                </Item>
                {data.scheme === "https" && data.certSha256 && (
                  <Item term={t("admin.plugin.lan.summaryCert")} testId="lan-summary-cert">
                    <Certificate sha256={data.certSha256} />
                  </Item>
                )}
                <Item term={t("admin.plugin.lan.sectionKey")} testId="lan-summary-key">
                  <span className="inline-flex flex-wrap items-center gap-2">
                    <span data-testid="lan-summary-key-text">{keySummary(data, t)}</span>
                    {keyed && (
                      data.secretNeedsReentry ? (
                        <Badge variant="warning" data-testid="lan-summary-key-state">{t("admin.plugin.lan.keyNeedsReentry")}</Badge>
                      ) : data.hasSecret ? (
                        <Badge variant="success" data-testid="lan-summary-key-state">{t("admin.plugin.lan.keyStoredShort")}</Badge>
                      ) : (
                        <Badge variant="warning" data-testid="lan-summary-key-state">{t("admin.plugin.lan.noKey")}</Badge>
                      )
                    )}
                  </span>
                </Item>
                {grantedAt && (
                  <Item term={t("admin.plugin.lan.summaryGranted")} testId="lan-summary-granted">
                    {t("admin.plugin.lan.grantedByOn", {
                      name: data.grantedByName || data.grantedBy || "",
                      date: grantedAt.toLocaleDateString(i18n.language, { dateStyle: "short" }),
                      time: grantedAt.toLocaleTimeString(i18n.language, { hour: "2-digit", minute: "2-digit" }),
                    })}
                  </Item>
                )}
              </dl>
              {data.scheme === "http" && <Callout data-testid="lan-summary-plain-http">{t("admin.plugin.lan.plainHttp")}</Callout>}
            </div>
          </>
        );
      })()}

      {showForm && (
        <div className="flex w-full max-w-[720px] flex-col gap-4" data-testid="lan-form">
          <Section title={t("admin.plugin.lan.sectionServer")} first testId="lan-section-server">
            <div className="flex flex-col gap-1.5">
              <span id={kindLabelId} className="text-sm font-medium text-[var(--text-muted)]">{t("admin.plugin.lan.serverKind")}</span>
              <KindCards
                options={kindOptions}
                value={kind}
                onChange={chooseKind}
                labelledBy={kindLabelId}
                describedBy={kindHintId}
              />
              <Hint id={kindHintId}>{t("admin.plugin.lan.serverKindHint")}</Hint>
            </div>
            <Input
              id={labelId}
              label={t("admin.plugin.lan.label")}
              placeholder={t("admin.plugin.lan.labelPlaceholder")}
              value={label}
              maxLength={MAX_LABEL_LEN}
              onChange={(e) => setLabel(e.target.value)}
              onBlur={() => setLabelTouched(true)}
              error={labelErrorShown && labelError ? t(labelError) : undefined}
              className={FIELD}
              data-testid="lan-label"
            />
          </Section>

          <Section title={t("admin.plugin.lan.sectionConnection")} testId="lan-section-connection">
            <Callout data-testid="lan-data-warning">{t("admin.plugin.lan.warning")}</Callout>
            <div className="flex flex-col gap-1">
              <label htmlFor={urlId} className="text-sm font-medium text-[var(--text-muted)]">{t("admin.plugin.lan.url")}</label>
              <div className="flex items-stretch">
                <div className="min-w-0 flex-1">
                  <Input
                    id={urlId}
                    placeholder="http://jellyfin:8096"
                    value={url}
                    onChange={(e) => { setUrl(e.target.value); resetProbe(); }}
                    aria-describedby={urlHintId}
                    autoComplete="off"
                    spellCheck={false}
                    className={`${FIELD} w-full rounded-r-none`}
                    data-testid="lan-url"
                  />
                </div>
                <Button
                  variant="secondary"
                  onClick={() => probeMut.mutate({ pluginId, data: { url: url.trim() } })}
                  loading={probeMut.isPending}
                  className="h-10 shrink-0 rounded-l-none border border-l-0 border-[var(--border)]"
                  data-testid="lan-check"
                  {...probeLock}
                  disabled={!!probeLock.disabled || !url.trim()}
                >
                  {t("admin.plugin.lan.check")}
                </Button>
              </div>
              <Hint id={urlHintId}>{t("admin.plugin.lan.urlHint")}</Hint>
            </div>

            {fresh && probe && !probe.reachable && (
              <p className="text-sm text-[var(--color-danger)]" role="alert" data-testid="lan-unreachable">
                {t("admin.plugin.lan.unreachable", { error: probe.error ?? "" })}
              </p>
            )}

            {reachable && probe && (
              <div
                className="flex flex-col gap-2 rounded-[var(--radius-md)] border border-[var(--border)] bg-[var(--surface-raised)] px-3 py-3"
                data-testid="lan-probe"
              >
                <Row label={t("admin.plugin.lan.resolvedIp")} testId="lan-probe-ip">
                  {probe.dynamicResolution ? t("admin.plugin.lan.dynamic") : <span className="font-mono">{probe.resolvedIp}</span>}
                </Row>
                {probe.plainHttp && <Callout live data-testid="lan-plain-http">{t("admin.plugin.lan.plainHttp")}</Callout>}
                {https && (
                  <>
                    <Row label={t("admin.plugin.lan.fingerprint")} testId="lan-probe-cert">
                      <span className="font-mono text-xs">{groupFingerprint(probe.certSha256)}</span>
                    </Row>
                    {probe.certSubject && <Row label={t("admin.plugin.lan.certSubject")}>{probe.certSubject}</Row>}
                    {probe.certNotAfter && (
                      <Row label={t("admin.plugin.lan.certExpiry")}>{new Date(probe.certNotAfter).toLocaleDateString(uiLocale())}</Row>
                    )}
                  </>
                )}
                <Checkbox
                  label={t(probe.dynamicResolution ? "admin.plugin.lan.confirmDynamic" : "admin.plugin.lan.confirmIp")}
                  checked={ipConfirmed}
                  onChange={setIpConfirmed}
                  data-testid="lan-confirm-ip"
                />
                {https && (
                  <Checkbox
                    label={t("admin.plugin.lan.confirmCert")}
                    checked={certConfirmed}
                    onChange={setCertConfirmed}
                    data-testid="lan-confirm-cert"
                  />
                )}
              </div>
            )}
          </Section>

          <Section title={t("admin.plugin.lan.sectionKey")} testId="lan-section-key">
            <div className="grid gap-3 sm:grid-cols-2">
              <Select
                label={t("admin.plugin.lan.injectPreset")}
                value={preset}
                onChange={(v) => choosePreset(v as Preset)}
                options={(Object.keys(PRESET_KEYS) as Preset[]).map((value) => ({ value, label: t(PRESET_KEYS[value]) }))}
                className="h-10"
                data-testid="lan-preset"
              />
              {preset === "custom" && (
                <Select
                  label={t("admin.plugin.lan.injectMode")}
                  value={mode}
                  onChange={setMode}
                  options={Object.entries(MODE_KEYS).map(([value, key]) => ({ value, label: t(key) }))}
                  className="h-10"
                  data-testid="lan-mode"
                />
              )}
            </div>
            {preset === "jellyfinQuery" && (
              <Hint testId="lan-preset-fallback">{t("admin.plugin.lan.presetJellyfinQueryHint")}</Hint>
            )}
            {mode !== "none" && (
              <>
                {preset === "custom" && (
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div>
                      <Input
                        label={t("admin.plugin.lan.injectName")}
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        list={`lan-names-${pluginId}-${sourceId || "new"}`}
                        autoComplete="off"
                        className={FIELD}
                        data-testid="lan-name"
                      />
                      <datalist id={`lan-names-${pluginId}-${sourceId || "new"}`}>
                        {NAME_SUGGESTIONS.map((n) => <option key={n} value={n} />)}
                      </datalist>
                    </div>
                    <div className="flex flex-col gap-1">
                      <Input
                        label={t("admin.plugin.lan.injectTemplate")}
                        value={template}
                        onChange={(e) => setTemplate(e.target.value)}
                        autoComplete="off"
                        spellCheck={false}
                        maxLength={MAX_TEMPLATE_LEN}
                        error={templateOk ? undefined : t("admin.plugin.lan.injectTemplateInvalid")}
                        className={`${FIELD} font-mono`}
                        data-testid="lan-template"
                      />
                      <Hint>{t("admin.plugin.lan.injectTemplateHint")}</Hint>
                    </div>
                  </div>
                )}
                <Input
                  label={t("admin.plugin.lan.secret")}
                  type="password"
                  autoComplete="new-password"
                  value={secret}
                  onChange={(e) => setSecret(e.target.value)}
                  placeholder={sameDestination ? t("admin.plugin.lan.secretKeep") : ""}
                  className={FIELD}
                  data-testid="lan-secret"
                />
              </>
            )}
          </Section>

          <div className="flex flex-col gap-2 border-t border-[var(--border)] pt-4">
            {!ready && (
              <Hint testId="lan-grant-hint">
                {reachable && confirmed && !keyOk ? t("admin.plugin.lan.keyRequired") : t("admin.plugin.lan.grantBlocked")}
              </Hint>
            )}
            <div className="flex justify-end gap-2">
              {(editing || onClose) && (
                <Button
                  variant="ghost"
                  onClick={() => {
                    setEditing(false);
                    resetProbe();
                    setSecret("");
                    setLabelTouched(false);
                    setAttempted(false);
                    onClose?.();
                  }}
                  data-testid="lan-cancel"
                >
                  {t("common.cancel")}
                </Button>
              )}
              <Button
                onClick={submit}
                loading={(setMut.isPending && !confirmRevoke) || addMut.isPending}
                data-testid="lan-grant"
                {...setLock}
                disabled={!!setLock.disabled || !ready || labelErrorShown}
              >
                {t(granted ? "admin.plugin.lan.grant" : "admin.plugin.lan.add")}
              </Button>
            </div>
          </div>
        </div>
      )}

      <Modal open={confirmRevoke} onClose={() => setConfirmRevoke(false)} title={t("admin.plugin.lan.revokeTitle")}>
        <p className="text-sm text-[var(--text-muted)] mb-4" data-testid="lan-revoke-text">
          {t("admin.plugin.lan.revokeConfirm", { label: data.label || displayUrl(data) })}
        </p>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={() => setConfirmRevoke(false)}>{t("common.cancel")}</Button>
          <Button
            variant="danger"
            loading={setMut.isPending}
            onClick={() => setMut.mutate({ pluginId, sourceId, data: { revoke: true } })}
            data-testid="lan-revoke-confirm"
            {...setLock}
          >
            {t("admin.plugin.lan.revoke")}
          </Button>
        </div>
      </Modal>
    </div>
  );
}
