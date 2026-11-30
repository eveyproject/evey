import { useTranslation } from "react-i18next";
import { KeyRound } from "lucide-react";
import { useAdminSystemServiceGetSystemInfo } from "@evey/api";
import type { V1SystemInfo } from "@evey/api";
import { ICON } from "@/constants/iconSizes";

type SecretNeedingReentry = NonNullable<NonNullable<V1SystemInfo["secrets"]>["needsReentry"]>[number];

// A stored secret the server cannot decrypt (its master key is missing or was
// replaced): the field reads as unset until the administrator types it again.
export function SecretReentryBadge() {
  const { t } = useTranslation();
  return (
    <span
      className="inline-flex items-center gap-1 text-xs px-1.5 py-0.5 rounded bg-[var(--surface-raised)] text-[var(--warning)]"
      title={t("admin.secrets.reentryHint")}
      data-testid="secret-reentry-badge"
    >
      <KeyRound size={ICON.xs} aria-hidden="true" />
      {t("admin.secrets.reentryBadge")}
    </span>
  );
}

// The plugin config form's notice: which secret fields must be typed again.
export function PluginConfigReentryNotice({ fields }: { fields: string[] | undefined }) {
  const { t } = useTranslation();
  if (!fields || fields.length === 0) return null;
  return (
    <p className="flex items-start gap-2 text-xs text-[var(--warning)]" role="status" data-testid="plugin-config-reentry">
      <KeyRound size={ICON.sm} aria-hidden="true" className="mt-0.5 shrink-0" />
      {t("admin.secrets.pluginFields", { fields: fields.join(", ") })}
    </p>
  );
}

function describe(t: ReturnType<typeof useTranslation>["t"], s: SecretNeedingReentry): string {
  const name = s.label || s.ref || "";
  switch (s.kind) {
    case "server_config":
      return t("admin.secrets.kindServerConfig", { key: s.ref ?? "" });
    case "plugin_config":
      return t("admin.secrets.kindPluginConfig", { plugin: name, field: s.field ?? "" });
    case "plugin_lan":
      return t("admin.secrets.kindPluginLan", { plugin: name });
    case "webhook":
      return t("admin.secrets.kindWebhook", { webhook: name, field: s.field ?? "" });
    default:
      return name;
  }
}

// The dashboard banner: the master key state and every secret that has to be
// typed again, from SystemInfo.secrets. Silent when all is well.
export function SecretsStatusBanner() {
  const { t } = useTranslation();
  const { data } = useAdminSystemServiceGetSystemInfo();
  const secrets = data?.secrets;
  if (!secrets) return null;
  const list = secrets.needsReentry ?? [];
  const keyOk = secrets.keyOk ?? false;
  if (keyOk && list.length === 0) return null;

  return (
    <div
      className="flex flex-col gap-2 rounded-[var(--radius-lg)] border border-[var(--warning)] bg-[var(--surface)] p-4"
      role="alert"
      data-testid="secrets-banner"
    >
      <p className="flex items-center gap-2 text-sm font-semibold text-[var(--text)]">
        <KeyRound size={ICON.md} className="text-[var(--warning)]" aria-hidden="true" />
        {keyOk ? t("admin.secrets.bannerTitle", { n: String(list.length) }) : t("admin.secrets.keyMissingTitle")}
      </p>
      {!keyOk && (
        <p className="text-xs text-[var(--text-muted)]">
          {t("admin.secrets.keyMissingBody")}
          {secrets.keyError ? <code className="ml-1 break-all">{secrets.keyError}</code> : null}
        </p>
      )}
      {list.length > 0 && (
        <>
          <p className="text-xs text-[var(--text-muted)]">{t("admin.secrets.bannerBody")}</p>
          <ul className="list-disc pl-5 text-xs text-[var(--text)]" data-testid="secrets-banner-list">
            {list.map((s) => (
              <li key={`${s.kind}|${s.ref}|${s.field}`}>{describe(t, s)}</li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}
