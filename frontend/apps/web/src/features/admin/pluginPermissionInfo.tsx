import { useTranslation } from "react-i18next";

// The plain-language line shown under a permission badge wherever the admin
// consents to it. Only the permissions whose name says too little are listed.
const PERMISSION_INFO_KEYS: Record<string, string> = {
  "network.lan": "admin.plugins.permissionInfo.networkLan",
  "history.import": "admin.plugins.permissionInfo.historyImport",
};

export function permissionInfoKey(permission: string): string | undefined {
  // Escalation lists carry "permission:<name>".
  const name = permission.startsWith("permission:") ? permission.slice("permission:".length) : permission;
  return PERMISSION_INFO_KEYS[name];
}

/** One explanation line per listed permission that has one; nothing otherwise. */
export function PermissionExplanations({ permissions, className = "" }: { permissions?: string[]; className?: string }) {
  const { t } = useTranslation();
  const lines = (permissions ?? [])
    .map((p) => ({ p, key: permissionInfoKey(p) }))
    .filter((x): x is { p: string; key: string } => !!x.key);
  if (lines.length === 0) return null;
  return (
    <ul className={`flex flex-col gap-0.5 text-xs text-[var(--text-muted)] ${className}`} data-testid="permission-explanations">
      {lines.map(({ p, key }) => (
        <li key={p}>
          <span className="font-mono">{p.replace(/^permission:/, "")}</span>: {t(key)}
        </li>
      ))}
    </ul>
  );
}
