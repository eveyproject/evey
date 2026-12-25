import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
  useAutomationServiceProbeAutomationTarget,
  useAutomationServicePreviewAutomation,
  useAutomationServiceSaveAutomation,
  useAutomationServiceListAutomationTriggers,
  useLibraryServiceListLibraries,
  useUserServiceListUsers,
  apiErrorMessage,
  type V1Automation,
  type V1AutomationPreview,
  type V1AutomationTargetProbe,
} from "@evey/api";
import { toast } from "@evey/store";
import { Button } from "@/components/ui/Button";
import { Input } from "@/components/ui/Input";
import { Select } from "@/components/ui/Select";
import { Switch } from "@/components/ui/Switch";
import { Textarea } from "@/components/ui/Textarea";
import { Badge } from "@/components/ui/Badge";
import { useDemoLockFor } from "@/hooks/useDemoMode";
import {
  HTTP_METHODS,
  buildSaveRequest,
  draftFrom,
  emptyDraft,
  exampleBody,
  insertVariable,
  urlOrigin,
  type AutomationDraft,
  type InjectMode,
} from "@evey/client";

interface Props {
  existing?: V1Automation;
  onSaved: () => void;
}

export function AutomationForm({ existing, onSaved }: Props) {
  const { t } = useTranslation();
  const [d, setD] = useState<AutomationDraft>(() => (existing ? draftFrom(existing) : emptyDraft()));
  const [probe, setProbe] = useState<V1AutomationTargetProbe | undefined>();
  const [probedOrigin, setProbedOrigin] = useState("");
  const { locked, lock } = useDemoLockFor("/evey.v1.AutomationService/SaveAutomation");

  const { data: meta } = useAutomationServiceListAutomationTriggers();
  const { data: libs } = useLibraryServiceListLibraries();
  const { data: users } = useUserServiceListUsers();

  const probeMut = useAutomationServiceProbeAutomationTarget({
    mutation: {
      // The answer is about the address that was sent, not the one on screen
      // when it arrives: an address typed meanwhile stays unchecked.
      onSuccess: (res, vars) => {
        setProbe(res);
        setProbedOrigin(urlOrigin(vars.data.url ?? ""));
      },
      onError: (err: Error) => {
        setProbe(undefined);
        toast.error(apiErrorMessage(err, t, t("admin.automations.checkFailed")));
      },
    },
  });
  const [preview, setPreview] = useState<V1AutomationPreview | undefined>();
  const previewMut = useAutomationServicePreviewAutomation({
    mutation: {
      onSuccess: (res) => setPreview(res),
      onError: (err: Error) => {
        setPreview(undefined);
        toast.error(apiErrorMessage(err, t, t("admin.automations.previewFailed")));
      },
    },
  });
  const save = useAutomationServiceSaveAutomation({
    mutation: {
      onSuccess: () => {
        toast.success(t("admin.automations.saved"));
        onSaved();
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t("admin.automations.saveFailed"))),
    },
  });

  const set = <K extends keyof AutomationDraft>(k: K, v: AutomationDraft[K]) => setD((prev) => ({ ...prev, [k]: v }));
  const checked = !!probe && probedOrigin === urlOrigin(d.url) && probedOrigin !== "";
  const isRequestTrigger = d.trigger.startsWith("media.request.");
  const variables = [...(isRequestTrigger ? meta?.requestVariables ?? [] : []), ...(meta?.commonVariables ?? [])];

  function addVariable(name: string) {
    const el = document.getElementById("automation-body") as HTMLTextAreaElement | null;
    const res = insertVariable(d.bodyTemplate, el?.selectionStart ?? d.bodyTemplate.length, name);
    set("bodyTemplate", res.value);
    requestAnimationFrame(() => {
      el?.focus();
      el?.setSelectionRange(res.caret, res.caret);
    });
  }

  function simulate() {
    const req = buildSaveRequest(d, probe);
    if (!req) {
      toast.error(t("admin.automations.headersInvalid"));
      return;
    }
    previewMut.mutate({ data: { ...req, secret: undefined } });
  }

  function submit(e: React.FormEvent) {
    e.preventDefault();
    const req = buildSaveRequest(d, probe);
    if (!req) {
      toast.error(t("admin.automations.headersInvalid"));
      return;
    }
    save.mutate({ data: req });
  }

  const libraryOptions = [
    { value: "", label: t("admin.automations.anyLibrary") },
    ...(libs?.libraries ?? []).map((l) => ({ value: l.id ?? "", label: l.name ?? "" })),
  ];
  const userOptions = [
    { value: "", label: t("admin.automations.anyUser") },
    ...(users?.users ?? []).map((u) => ({ value: u.id ?? "", label: u.username ?? "" })),
  ];

  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <Input label={t("admin.automations.name")} value={d.name} onChange={(e) => set("name", e.target.value)} maxLength={80} required />

      <div className="flex flex-col gap-1">
        <Select
          label={t("admin.automations.trigger")}
          value={d.trigger}
          onChange={(v) => set("trigger", v)}
          options={(meta?.triggers ?? [d.trigger]).map((tr) => ({ value: tr, label: t(`admin.automations.triggerLabel.${tr.replaceAll(".", "_")}`, { defaultValue: tr }) }))}
        />
        <p className="text-xs font-mono text-[var(--text-muted)]" data-testid="automation-trigger-name">
          {d.trigger}
        </p>
      </div>

      <fieldset className="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <legend className="text-sm font-medium text-[var(--text-muted)] mb-1">{t("admin.automations.filter")}</legend>
        <Select
          label={t("admin.automations.filterMediaType")}
          value={d.filterMediaType}
          onChange={(v) => set("filterMediaType", v)}
          options={[
            { value: "", label: t("admin.automations.anyMediaType") },
            { value: "movie", label: t("admin.automations.mediaMovie") },
            { value: "tv", label: t("admin.automations.mediaTv") },
            { value: "music", label: t("admin.automations.mediaMusic") },
          ]}
        />
        <Select label={t("admin.automations.filterLibrary")} value={d.filterLibraryId} onChange={(v) => set("filterLibraryId", v)} options={libraryOptions} />
        <Select label={t("admin.automations.filterUser")} value={d.filterUserId} onChange={(v) => set("filterUserId", v)} options={userOptions} />
      </fieldset>

      <div role="radiogroup" aria-label={t("admin.automations.action")} className="grid grid-cols-1 sm:grid-cols-2 gap-2">
        {(["http", "webhook"] as const).map((a) => (
          <button
            key={a}
            type="button"
            role="radio"
            aria-checked={d.action === a}
            onClick={() => set("action", a)}
            className="flex flex-col items-start justify-start gap-0.5 text-left p-3 rounded-[var(--radius-md)] border transition-colors-fast"
            style={{ borderColor: d.action === a ? "var(--accent)" : "var(--border)", background: "var(--surface-raised)" }}
          >
            <span className="block font-medium text-[var(--text)]">{t(`admin.automations.action_${a}`)}</span>
            <span className="block text-xs text-[var(--text-muted)]">{t(`admin.automations.action_${a}_hint`)}</span>
          </button>
        ))}
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex flex-col items-stretch gap-2 sm:flex-row sm:items-end">
          {d.action === "http" && (
            <div className="sm:w-28">
              <Select label={t("admin.automations.method")} value={d.method} onChange={(v) => set("method", v)} options={HTTP_METHODS.map((m) => ({ value: m, label: m }))} />
            </div>
          )}
          <div className="min-w-0 sm:flex-1">
            <Input
              label={t("admin.automations.url")}
              value={d.url}
              onChange={(e) => set("url", e.target.value)}
              placeholder="http://192.168.1.20:7878/api/v3/movie"
              required
            />
          </div>
          <Button type="button" variant="secondary" loading={probeMut.isPending} disabled={!urlOrigin(d.url) || locked} onClick={() => probeMut.mutate({ data: { url: d.url } })} {...lock}>
            {t("admin.automations.check")}
          </Button>
        </div>
        <p className="text-xs text-[var(--text-muted)]">{t("admin.automations.urlHint")}</p>
        {checked && probe && <ProbePanel probe={probe} />}
      </div>

      <Textarea
        label={t("admin.automations.headers")}
        value={d.headersText}
        onChange={(e) => set("headersText", e.target.value)}
        rows={2}
        placeholder="Accept: application/json"
      />

      {d.action === "http" ? (
        <>
          <div className="flex flex-col gap-1">
            <Textarea
              id="automation-body"
              label={t("admin.automations.body")}
              value={d.bodyTemplate}
              onChange={(e) => set("bodyTemplate", e.target.value)}
              rows={8}
              placeholder={exampleBody(d.trigger)}
              className="font-mono text-xs"
            />
            <p className="text-xs text-[var(--text-muted)]">
              {t("admin.automations.bodyHint")}{" "}
              {d.bodyTemplate === "" && (
                <button type="button" onClick={() => set("bodyTemplate", exampleBody(d.trigger))} className="underline text-[var(--text)]">
                  {t("admin.automations.bodyExample")}
                </button>
              )}
            </p>
            <div className="flex flex-wrap gap-1" aria-label={t("admin.automations.variables")}>
              {variables.map((v) => (
                <button key={v} type="button" onClick={() => addVariable(v)} className="px-2 py-0.5 rounded text-xs font-mono bg-[var(--surface-raised)] text-[var(--text-muted)] hover:text-[var(--text)]">
                  {`{{${v}}}`}
                </button>
              ))}
            </div>
          </div>
          <fieldset className="grid grid-cols-1 sm:grid-cols-3 gap-3 items-end">
            <legend className="text-sm font-medium text-[var(--text-muted)] mb-1">{t("admin.automations.key")}</legend>
            <Select
              label={t("admin.automations.injectMode")}
              value={d.injectMode}
              onChange={(v) => set("injectMode", v as InjectMode)}
              options={[
                { value: "none", label: t("admin.automations.injectNone") },
                { value: "header", label: t("admin.automations.injectHeader") },
                { value: "query", label: t("admin.automations.injectQuery") },
              ]}
            />
            {d.injectMode !== "none" && (
              <>
                <Input label={t("admin.automations.injectName")} value={d.injectName} onChange={(e) => set("injectName", e.target.value)} placeholder={d.injectMode === "query" ? "apikey" : "X-Api-Key"} />
                <Input label={t("admin.automations.injectTemplate")} value={d.injectValueTemplate} onChange={(e) => set("injectValueTemplate", e.target.value)} />
                <div className="sm:col-span-3">
                  <Input
                    type="password"
                    autoComplete="new-password"
                    label={t("admin.automations.secret")}
                    value={d.secret}
                    onChange={(e) => set("secret", e.target.value)}
                    placeholder={existing?.hasSecret ? t("admin.automations.secretKept") : ""}
                  />
                </div>
              </>
            )}
          </fieldset>
        </>
      ) : (
        <Input
          type="password"
          autoComplete="new-password"
          label={t("admin.automations.signingSecret")}
          value={d.secret}
          onChange={(e) => set("secret", e.target.value)}
          placeholder={existing?.hasSecret ? t("admin.automations.secretKept") : ""}
        />
      )}

      <div className="flex items-center gap-2">
        <Switch checked={d.enabled} onChange={() => set("enabled", !d.enabled)} label={t("admin.automations.enabled")} />
        <span className="text-sm text-[var(--text)]">{t("admin.automations.enabled")}</span>
      </div>

      {preview && <PreviewPanel preview={preview} />}

      <div className="flex justify-end gap-2 flex-wrap">
        {!checked && <p className="text-xs text-[var(--text-muted)] self-center">{t("admin.automations.checkFirst")}</p>}
        <Button type="button" variant="secondary" loading={previewMut.isPending} disabled={!urlOrigin(d.url)} onClick={simulate}>
          {t("admin.automations.preview")}
        </Button>
        <Button type="submit" variant="primary" loading={save.isPending} disabled={!checked || !d.name.trim() || locked} {...lock}>
          {existing ? t("admin.automations.saveChanges") : t("admin.automations.create")}
        </Button>
      </div>
    </form>
  );
}

function ProbePanel({ probe }: { probe: V1AutomationTargetProbe }) {
  const { t } = useTranslation();
  const lan = probe.network === "lan";
  return (
    <div className="rounded-[var(--radius-md)] p-3 text-sm flex flex-col gap-1" style={{ background: "var(--surface-raised)" }} data-testid="automation-probe">
      <div className="flex gap-2 items-center flex-wrap">
        <Badge variant={lan ? "warning" : "default"}>{lan ? t("admin.automations.networkLan") : t("admin.automations.networkPublic")}</Badge>
        <span className="font-mono text-xs">{probe.resolvedIp}</span>
        {probe.dynamicResolution && <span className="text-xs text-[var(--text-muted)]">{t("admin.automations.dynamic")}</span>}
        <Badge variant={probe.reachable ? "success" : "error"}>{probe.reachable ? t("admin.automations.reachable") : t("admin.automations.unreachable")}</Badge>
      </div>
      {lan && <p className="text-xs text-[var(--text-muted)]">{t("admin.automations.lanPinned", { ip: probe.resolvedIp })}</p>}
      {lan && probe.plainHttp && <p className="text-xs text-[var(--color-warning)]">{t("admin.automations.plainHttpWarning")}</p>}
      {probe.certSha256 && (
        <p className="text-xs break-all text-[var(--text-muted)]">
          {t("admin.automations.certKey")} <span className="font-mono">{probe.certSha256}</span>
        </p>
      )}
      {probe.error && <p className="text-xs text-[var(--color-danger)]">{probe.error}</p>}
    </div>
  );
}

function PreviewPanel({ preview }: { preview: V1AutomationPreview }) {
  const { t } = useTranslation();
  const head = [`${preview.method ?? ""} ${preview.url ?? ""}`, ...(preview.headers ?? []).map((h) => `${h.name}: ${h.value}`)].join("\n");
  return (
    <div className="rounded-[var(--radius-md)] p-3 text-sm flex flex-col gap-2" style={{ background: "var(--surface-raised)" }} data-testid="automation-preview">
      <p className="text-xs text-[var(--text-muted)]">{t("admin.automations.previewHint")}</p>
      {preview.error ? (
        <p className="text-xs text-[var(--color-danger)]">{preview.error}</p>
      ) : (
        <pre className="font-mono text-xs whitespace-pre-wrap break-all text-[var(--text)]">{preview.body ? `${head}\n\n${preview.body}` : head}</pre>
      )}
    </div>
  );
}
