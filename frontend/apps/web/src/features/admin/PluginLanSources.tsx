import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ChevronDown, ChevronRight, Plus } from "lucide-react";
import { useAdminPluginServiceListPluginLanDestinations } from "@evey/api";
import type { V1PluginLanDestination } from "@evey/api";
import { Button } from "@/components/ui/Button";
import { Spinner } from "@/components/ui/Spinner";
import { Badge } from "@/components/ui/Badge";
import { useDemoLockFor } from "@/hooks/useDemoMode";
import { HistoryImportScope, PluginHistoryImport } from "./PluginHistoryImport";
import { PluginLanDestination, displayUrl, serverKindIcon, serverKindLabel } from "./PluginLanDestination";

function needsAttention(d: V1PluginLanDestination): boolean {
  return !!d.addressChanged || !!d.secretNeedsReentry;
}

function SourceCard({
  pluginId,
  source,
  otherLabels,
  historyImport,
  open,
  onToggle,
}: {
  pluginId: string;
  source: V1PluginLanDestination;
  otherLabels: string[];
  historyImport: boolean;
  open: boolean;
  onToggle: () => void;
}) {
  const { t } = useTranslation();
  const id = source.sourceId ?? "";
  const bodyId = `lan-source-body-${pluginId}-${id}`;
  const KindIcon = serverKindIcon(source.serverKind);
  // The open card's Change and Revoke buttons are rendered here by the body.
  const [actionsSlot, setActionsSlot] = useState<HTMLDivElement | null>(null);
  return (
    <div className="rounded border border-[var(--border)]" data-testid={`lan-source-${id}`}>
      <div className="flex items-start gap-2 px-3 py-2 max-sm:flex-wrap">
        <button
          type="button"
          className="flex min-w-0 flex-1 items-start gap-2 text-left max-sm:basis-full"
          aria-expanded={open}
          aria-controls={bodyId}
          onClick={onToggle}
          data-testid={`lan-source-toggle-${id}`}
        >
          <span className="mt-0.5 text-[var(--text-muted)]" aria-hidden="true">
            {open ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
          </span>
          <span className="min-w-0 flex-1">
            <span className="block text-sm font-semibold text-[var(--text)] break-words" data-testid={`lan-source-title-${id}`}>
              {source.label || displayUrl(source)}
            </span>
            <span
              className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-[var(--text-muted)]"
              data-testid={`lan-source-subtitle-${id}`}
            >
              <Badge className="gap-1" data-testid={`lan-source-kind-${id}`}>
                <KindIcon size={12} aria-hidden="true" />
                {serverKindLabel(source.serverKind, t)}
              </Badge>{" "}
              <span className="font-mono break-all">{displayUrl(source)}</span>
            </span>
          </span>
          {needsAttention(source) && (
            <span className="text-xs text-[var(--text)]" data-testid={`lan-source-attention-${id}`}>
              {t("admin.plugin.page.lanNeedsAttention")}
            </span>
          )}
        </button>
        <div ref={setActionsSlot} className="flex shrink-0 empty:hidden max-sm:pl-6" data-testid={`lan-source-actions-${id}`} />
      </div>
      {open && (
        <div id={bodyId} className="flex flex-col gap-4 border-t border-[var(--border)] px-3 py-3">
          <PluginLanDestination pluginId={pluginId} source={source} otherLabels={otherLabels} actionsSlot={actionsSlot} />
          {historyImport && (
            <section className="flex flex-col gap-2 border-t border-[var(--border)] pt-3" data-testid={`lan-source-import-${id}`}>
              <h3 className="text-sm font-semibold text-[var(--text)]">{t("admin.plugin.historyImport.title")}</h3>
              <PluginHistoryImport pluginId={pluginId} sourceId={id} granted={!!source.granted} />
            </section>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * The servers of the admin's network a plugin holding "network.lan" may reach,
 * one card per source. For a plugin that also holds "history.import", each
 * card carries the import from that server: two servers side by side keep
 * their own mapping, preview and report.
 */
/**
 * The calls the plugin's manifest declares on its servers (lan_routes): the
 * key Evey adds usually opens the whole server, so Evey refuses every other
 * call. Shown before the administrator grants a server.
 */
export function LanRoutesList({ routes }: { routes: string[] }) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col gap-1" data-testid="lan-routes">
      <p className="text-xs font-medium text-[var(--text)]">{t("admin.plugin.lan.routesTitle")}</p>
      {routes.length === 0 ? (
        <p className="text-xs text-[var(--color-danger)]">{t("admin.plugin.lan.routesNone")}</p>
      ) : (
        <ul className="flex flex-wrap gap-1.5">
          {routes.map((r) => (
            <li key={r}>
              <code className="text-xs px-1.5 py-0.5 rounded bg-[var(--surface-raised)] text-[var(--text)]">{r}</code>
            </li>
          ))}
        </ul>
      )}
      <p className="text-xs text-[var(--text-muted)]">{t("admin.plugin.lan.routesHelp")}</p>
    </div>
  );
}

export function PluginLanSources({ pluginId, historyImport, lanRoutes = [] }: { pluginId: string; historyImport: boolean; lanRoutes?: string[] }) {
  const { t } = useTranslation();
  const { lock: setLock } = useDemoLockFor("/evey.v1.AdminPluginService/SetPluginLanDestination");
  const { data, isLoading } = useAdminPluginServiceListPluginLanDestinations(pluginId);
  const [adding, setAdding] = useState(false);
  // Only the cards the admin toggled are stored; the others follow "first one open".
  const [toggled, setToggled] = useState<Record<string, boolean>>({});

  if (isLoading) {
    return <div className="flex justify-center py-3"><Spinner /></div>;
  }
  if (!data?.permissionDeclared) return null;

  const sources = (data.destinations ?? []).filter((d) => d.sourceId);
  const labels = sources.map((d) => d.label ?? "");

  return (
    <div className="flex flex-col gap-3" data-testid="plugin-lan-sources">
      <p className="text-xs text-[var(--text-muted)]">{t("admin.plugin.lan.description")}</p>
      <LanRoutesList routes={lanRoutes} />
      {historyImport && (
        <>
          <p className="text-xs text-[var(--text-muted)]">{t("admin.plugin.historyImport.description")}</p>
          <HistoryImportScope />
        </>
      )}

      {sources.length === 0 && !adding && (
        <p className="text-sm text-[var(--text-muted)]" data-testid="lan-no-sources">{t("admin.plugin.lan.noServers")}</p>
      )}

      {sources.map((d, i) => {
        const id = d.sourceId!;
        const open = toggled[id] ?? i === 0;
        return (
          <SourceCard
            key={id}
            pluginId={pluginId}
            source={d}
            otherLabels={labels.filter((_, j) => j !== i)}
            historyImport={historyImport}
            open={open}
            onToggle={() => setToggled((cur) => ({ ...cur, [id]: !open }))}
          />
        );
      })}

      {adding ? (
        <div className="flex flex-col gap-2 rounded border border-[var(--border)] px-3 py-3" data-testid="lan-add-form">
          <h3 className="text-sm font-semibold text-[var(--text)]">{t("admin.plugin.lan.addServer")}</h3>
          <PluginLanDestination pluginId={pluginId} otherLabels={labels} onClose={() => setAdding(false)} />
        </div>
      ) : (
        <div className="flex justify-start">
          <Button variant="secondary" onClick={() => setAdding(true)} data-testid="lan-add" {...setLock}>
            <Plus size={14} aria-hidden="true" /> {t("admin.plugin.lan.addServer")}
          </Button>
        </div>
      )}
    </div>
  );
}
