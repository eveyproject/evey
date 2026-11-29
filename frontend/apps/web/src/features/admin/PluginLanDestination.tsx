import { useState, type ReactNode } from "react";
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
import { Checkbox } from "@/components/ui/Checkbox";
import { Modal } from "@/components/ui/Modal";
import { useDemoLockFor } from "@/hooks/useDemoMode";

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
export const SERVER_KINDS: { value: string; labelKey: string; preset?: keyof typeof LAN_PRESETS }[] = [
  { value: "", labelKey: "admin.plugin.lan.serverKindAuto" },
  { value: "jellyfin", labelKey: "admin.plugin.lan.serverKindJellyfin", preset: "jellyfin" },
  { value: "plex", labelKey: "admin.plugin.lan.serverKindPlex", preset: "plex" },
];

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
  return `${d.scheme}://${d.host}:${d.port}`;
}

function Row({ label, children, testId }: { label: string; children: ReactNode; testId?: string }) {
  return (
    <div className="flex flex-wrap gap-x-2 text-sm" data-testid={testId}>
      <span className="text-[var(--text-muted)]">{label}:</span>
      <span className="text-[var(--text)] break-all">{children}</span>
    </div>
  );
}

function Warning({ children, testId }: { children: ReactNode; testId?: string }) {
  return (
    <p
      className="rounded border px-3 py-2 text-xs border-[var(--badge-warning-text,#fde047)] bg-[var(--badge-warning-bg,rgba(120,53,15,0.3))] text-[var(--text)]"
      role="alert"
      data-testid={testId}
    >
      {children}
    </p>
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
}: {
  pluginId: string;
  source?: V1PluginLanDestination;
  otherLabels?: string[];
  onClose?: () => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { lock: probeLock } = useDemoLockFor("/evey.v1.AdminPluginService/ProbePluginLanDestination");
  const { lock: setLock } = useDemoLockFor("/evey.v1.AdminPluginService/SetPluginLanDestination");
  const data: V1PluginLanDestination = source ?? {};
  const sourceId = source?.sourceId ?? "";
  const [editing, setEditing] = useState(false);
  const [label, setLabel] = useState("");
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
    setEditing(true);
  };

  const fresh = !!probe && probedUrl === url.trim();
  const reachable = fresh && !!probe?.reachable;
  const https = reachable && !probe?.plainHttp;
  // The stored key survives only when the destination is the same one.
  const sameDestination =
    granted && fresh && !!data.hasSecret && !data.secretNeedsReentry &&
    probe?.scheme === data.scheme && probe?.host === data.host && probe?.port === data.port &&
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
  const confirmed = ipConfirmed && (!https || certConfirmed);
  const canGrant = reachable && confirmed && keyOk && !labelError && (!https || !!probe?.certSha256);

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
  const kindOptions = SERVER_KINDS.map((k) => ({ value: k.value, label: t(k.labelKey) }));
  // A kind some other client stored stays selectable instead of reading as "auto".
  if (kind && !SERVER_KINDS.some((k) => k.value === kind)) kindOptions.push({ value: kind, label: kind });

  return (
    <div className="flex flex-col gap-3" data-testid="plugin-lan-destination">
      {granted && data.addressChanged && (
        <Warning testId="lan-address-changed">
          {t("admin.plugin.lan.addressChanged", { ip: data.currentIp ?? "", pinned: data.pinnedIp ?? "" })}
        </Warning>
      )}

      {granted && data.secretNeedsReentry && (
        <Warning testId="lan-secret-reentry">{t("admin.plugin.lan.secretNeedsReentry")}</Warning>
      )}

      {granted && !editing && (
        <div className="flex flex-col gap-1" data-testid="lan-summary">
          <Row label={t("admin.plugin.lan.summaryUrl")}>
            <span className="font-mono">{destinationUrl(data)}</span>
          </Row>
          <Row label={t("admin.plugin.lan.resolvedIp")}>
            {data.dynamicResolution ? t("admin.plugin.lan.dynamic") : <span className="font-mono">{data.pinnedIp}</span>}
          </Row>
          {data.scheme === "https" && data.certSha256 && (
            <Row label={t("admin.plugin.lan.fingerprint")}>
              <span className="font-mono text-xs">{groupFingerprint(data.certSha256)}</span>
            </Row>
          )}
          {data.scheme === "http" && <Warning>{t("admin.plugin.lan.plainHttp")}</Warning>}
          <Row label={t("admin.plugin.lan.summaryInject")} testId="lan-summary-key">
            {t(MODE_KEYS[data.injectMode ?? "none"] ?? MODE_KEYS.none)}
            {data.injectMode && data.injectMode !== "none" && (
              <>
                {" "}<span className="font-mono">{data.injectName}</span>
                {data.injectValueTemplate && data.injectValueTemplate !== KEY_PLACEHOLDER && (
                  <>{" "}<span className="font-mono" data-testid="lan-summary-template">{data.injectValueTemplate}</span></>
                )}
                {" - "}
                {data.secretNeedsReentry
                  ? t("admin.plugin.lan.keyNeedsReentry")
                  : data.hasSecret ? t("admin.plugin.lan.keyStored") : t("admin.plugin.lan.noKey")}
              </>
            )}
          </Row>
          {data.grantedAt && (
            <p className="text-xs text-[var(--text-muted)]">
              {t("admin.plugin.lan.grantedBy", {
                name: data.grantedByName || data.grantedBy || "",
                when: new Date(data.grantedAt).toLocaleString(),
              })}
            </p>
          )}
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="secondary" onClick={startChange} data-testid="lan-change" {...setLock}>
              {t("admin.plugin.lan.change")}
            </Button>
            <Button variant="danger" onClick={() => setConfirmRevoke(true)} data-testid="lan-revoke" {...setLock}>
              {t("admin.plugin.lan.revoke")}
            </Button>
          </div>
        </div>
      )}

      {showForm && (
        <div className="flex flex-col gap-3" data-testid="lan-form">
          <Warning testId="lan-data-warning">{t("admin.plugin.lan.warning")}</Warning>
          <Input
            label={t("admin.plugin.lan.label")}
            placeholder={t("admin.plugin.lan.labelPlaceholder")}
            value={label}
            maxLength={MAX_LABEL_LEN}
            onChange={(e) => setLabel(e.target.value)}
            error={label.trim() && labelError ? t(labelError) : undefined}
            data-testid="lan-label"
          />
          <Select
            label={t("admin.plugin.lan.serverKind")}
            value={kind}
            onChange={chooseKind}
            options={kindOptions}
            data-testid="lan-server-kind"
          />
          <p className="text-xs text-[var(--text-muted)]">{t("admin.plugin.lan.serverKindHint")}</p>
          <div className="flex gap-2 items-end">
            <div className="flex-1">
              <Input
                label={t("admin.plugin.lan.url")}
                placeholder="http://jellyfin:8096"
                value={url}
                onChange={(e) => { setUrl(e.target.value); resetProbe(); }}
                data-testid="lan-url"
              />
            </div>
            <Button
              variant="secondary"
              onClick={() => probeMut.mutate({ pluginId, data: { url: url.trim() } })}
              loading={probeMut.isPending}
              data-testid="lan-check"
              {...probeLock}
              disabled={!!probeLock.disabled || !url.trim()}
            >
              {t("admin.plugin.lan.check")}
            </Button>
          </div>
          <p className="text-xs text-[var(--text-muted)]">{t("admin.plugin.lan.urlHint")}</p>

          {fresh && probe && !probe.reachable && (
            <p className="text-sm text-[var(--color-danger)]" role="alert" data-testid="lan-unreachable">
              {t("admin.plugin.lan.unreachable", { error: probe.error ?? "" })}
            </p>
          )}

          {reachable && probe && (
            <div className="flex flex-col gap-2 border border-[var(--border)] rounded px-3 py-2" data-testid="lan-probe">
              <Row label={t("admin.plugin.lan.resolvedIp")} testId="lan-probe-ip">
                {probe.dynamicResolution ? t("admin.plugin.lan.dynamic") : <span className="font-mono">{probe.resolvedIp}</span>}
              </Row>
              {probe.plainHttp && <Warning testId="lan-plain-http">{t("admin.plugin.lan.plainHttp")}</Warning>}
              {https && (
                <>
                  <Row label={t("admin.plugin.lan.fingerprint")} testId="lan-probe-cert">
                    <span className="font-mono text-xs">{groupFingerprint(probe.certSha256)}</span>
                  </Row>
                  {probe.certSubject && <Row label={t("admin.plugin.lan.certSubject")}>{probe.certSubject}</Row>}
                  {probe.certNotAfter && (
                    <Row label={t("admin.plugin.lan.certExpiry")}>{new Date(probe.certNotAfter).toLocaleDateString()}</Row>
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

          <Select
            label={t("admin.plugin.lan.injectPreset")}
            value={preset}
            onChange={(v) => choosePreset(v as Preset)}
            options={(Object.keys(PRESET_KEYS) as Preset[]).map((value) => ({ value, label: t(PRESET_KEYS[value]) }))}
            data-testid="lan-preset"
          />
          {preset === "jellyfinQuery" && (
            <p className="text-xs text-[var(--text-muted)]" data-testid="lan-preset-fallback">
              {t("admin.plugin.lan.presetJellyfinQueryHint")}
            </p>
          )}
          {preset === "custom" && (
            <Select
              label={t("admin.plugin.lan.injectMode")}
              value={mode}
              onChange={setMode}
              options={Object.entries(MODE_KEYS).map(([value, key]) => ({ value, label: t(key) }))}
              data-testid="lan-mode"
            />
          )}
          {mode !== "none" && (
            <>
              {preset === "custom" && (
                <>
                  <Input
                    label={t("admin.plugin.lan.injectName")}
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    list={`lan-names-${pluginId}-${sourceId || "new"}`}
                    autoComplete="off"
                    data-testid="lan-name"
                  />
                  <datalist id={`lan-names-${pluginId}-${sourceId || "new"}`}>
                    {NAME_SUGGESTIONS.map((n) => <option key={n} value={n} />)}
                  </datalist>
                  <Input
                    label={t("admin.plugin.lan.injectTemplate")}
                    value={template}
                    onChange={(e) => setTemplate(e.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                    maxLength={MAX_TEMPLATE_LEN}
                    error={templateOk ? undefined : t("admin.plugin.lan.injectTemplateInvalid")}
                    data-testid="lan-template"
                  />
                  <p className="text-xs text-[var(--text-muted)]">{t("admin.plugin.lan.injectTemplateHint")}</p>
                </>
              )}
              <Input
                label={t("admin.plugin.lan.secret")}
                type="password"
                autoComplete="new-password"
                value={secret}
                onChange={(e) => setSecret(e.target.value)}
                placeholder={sameDestination ? t("admin.plugin.lan.secretKeep") : ""}
                data-testid="lan-secret"
              />
            </>
          )}

          {!canGrant && (
            <p className="text-xs text-[var(--text-muted)]" data-testid="lan-grant-hint">
              {labelError
                ? t(labelError)
                : reachable && confirmed && !keyOk ? t("admin.plugin.lan.keyRequired") : t("admin.plugin.lan.grantBlocked")}
            </p>
          )}
          <div className="flex justify-end gap-2">
            {(editing || onClose) && (
              <Button
                variant="ghost"
                onClick={() => { setEditing(false); resetProbe(); setSecret(""); onClose?.(); }}
                data-testid="lan-cancel"
              >
                {t("common.cancel")}
              </Button>
            )}
            <Button
              onClick={grant}
              loading={(setMut.isPending && !confirmRevoke) || addMut.isPending}
              data-testid="lan-grant"
              {...setLock}
              disabled={!!setLock.disabled || !canGrant}
            >
              {t(granted ? "admin.plugin.lan.grant" : "admin.plugin.lan.add")}
            </Button>
          </div>
        </div>
      )}

      <Modal open={confirmRevoke} onClose={() => setConfirmRevoke(false)} title={t("admin.plugin.lan.revokeTitle")}>
        <p className="text-sm text-[var(--text-muted)] mb-4" data-testid="lan-revoke-text">
          {t("admin.plugin.lan.revokeConfirm", { label: data.label || destinationUrl(data) })}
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
