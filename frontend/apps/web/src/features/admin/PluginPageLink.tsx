import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { ChevronRight } from "lucide-react";
import { useAdminPluginServiceGetPluginLanDestination } from "@evey/api";

/**
 * The plugin card's short summary of what Evey draws on the plugin's own page
 * (LAN server, history import), with the link to it. The panels themselves
 * live on that page only.
 */
export function PluginPageLink({ pluginId, lan, historyImport }: { pluginId: string; lan: boolean; historyImport: boolean }) {
  const { t } = useTranslation();
  const { data: dest } = useAdminPluginServiceGetPluginLanDestination(pluginId, { query: { enabled: lan } });
  let lanState = "";
  if (lan && dest) {
    if (!dest.granted) lanState = t("admin.plugin.page.lanNotSet");
    else if (dest.addressChanged || dest.secretNeedsReentry) lanState = t("admin.plugin.page.lanNeedsAttention");
    else lanState = `${dest.scheme}://${dest.host}:${dest.port}`;
  }
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded border border-[var(--border)] px-3 py-2 text-xs" data-testid="plugin-page-summary">
      <ul className="flex flex-col gap-0.5 text-[var(--text-muted)] min-w-0">
        {lan && (
          <li data-testid="plugin-page-summary-lan">
            {t("admin.plugin.lan.title")}
            {lanState && <>: <span className="text-[var(--text)] break-all">{lanState}</span></>}
          </li>
        )}
        {historyImport && <li data-testid="plugin-page-summary-history">{t("admin.plugin.historyImport.title")}</li>}
      </ul>
      <Link
        to="/admin/extensions/$pluginId"
        params={{ pluginId }}
        className="inline-flex items-center gap-1 text-sm text-[var(--accent)] hover:underline"
        data-testid="plugin-page-link"
      >
        {t("admin.plugin.page.open")} <ChevronRight size={14} aria-hidden="true" />
      </Link>
    </div>
  );
}
