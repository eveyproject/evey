import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft, Puzzle } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Badge } from "@/components/ui/Badge";
import { Card } from "@/components/ui/Card";
import { PageHeader } from "@/components/ui/PageHeader";
import { Spinner } from "@/components/ui/Spinner";
import { PluginLanSources } from "@/features/admin/PluginLanSources";
import { useCorePagePlugins } from "@/features/admin/pluginCorePage";
import { PluginIframe } from "@/features/plugins/PluginIframe";
import { usePluginSlotEntries } from "@/features/plugins/usePluginSlot";
import { restoreTrashed, useTrashConfirm } from "@/features/plugins/useTrashConfirm";

export const Route = createLazyFileRoute("/_auth/admin/extensions/$pluginId")({
  component: PluginExtensionPage,
});

// Dedicated full-page route for a plugin: its admin.nav module, and the
// sections Evey draws itself for a plugin holding "history.import" or
// "network.lan" (its LAN servers, each carrying the history import from it). The sidebar entry
// links here (instead of embedding the iframe inline), giving the plugin a
// real /admin URL to render into. The bridge's navigate() cannot be used to
// reach this or any other /admin/* route from inside the iframe - the
// allow-list (isAllowedNavPath) only covers /home, /library, /media, /player,
// /settings, /search.
function PluginExtensionPage() {
  const { t } = useTranslation();
  const { pluginId } = Route.useParams();
  const entry = usePluginSlotEntries("admin.nav").find((e) => e.pluginId === pluginId);
  const { plugins: corePlugins, isLoading: coreLoading } = useCorePagePlugins();
  const core = corePlugins.find((p) => p.pluginId === pluginId);
  const name = entry?.name ?? core?.name ?? pluginId;
  // evey.media.trash is answered only for a plugin granted media.trash, and
  // always through Evey's own confirmation.
  const trash = useTrashConfirm();
  const canTrash = !!entry?.hostPermissions?.includes("media.trash");

  return (
    <div className="p-6">
      <Link
        to="/admin/plugins"
        className="inline-flex items-center gap-1 text-sm text-[var(--text-muted)] hover:text-[var(--text)] mb-4"
      >
        <ChevronLeft size={16} /> {t("admin.plugins.title")}
      </Link>
      {entry || core ? (
        <>
          <PageHeader
            title={name}
            subtitle={core ? t("admin.plugin.page.subtitle") : t("admin.plugins.pageProvidedBy")}
            actions={
              <Badge className="gap-1">
                <Puzzle size={12} aria-hidden="true" /> {t("admin.plugins.pageBadge")}
              </Badge>
            }
          />
          {core && (
            <div className="mt-4 flex flex-col gap-4" data-testid="plugin-core-sections">
              {core.lan && (
                <Card>
                  <h2 className="text-sm font-semibold mb-2 text-[var(--text)]">{t("admin.plugin.lan.title")}</h2>
                  <PluginLanSources pluginId={core.pluginId} historyImport={core.historyImport} />
                </Card>
              )}
              {core.historyImport && !core.lan && (
                <Card>
                  <h2 className="text-sm font-semibold mb-2 text-[var(--text)]">{t("admin.plugin.historyImport.title")}</h2>
                  <p className="text-xs text-[var(--text-muted)]" data-testid="history-needs-lan">
                    {t("admin.plugin.historyImport.needsLan")}
                  </p>
                </Card>
              )}
            </div>
          )}
          {entry && (
            <div className="mt-4">
              {core && <p className="text-xs text-[var(--text-muted)] mb-2">{t("admin.plugins.pageProvidedBy")}</p>}
              <PluginIframe
                pluginId={entry.pluginId}
                slot="admin.nav"
                src={entry.entryPath}
                externalFetch={entry.externalFetch}
                onTrashRequest={canTrash ? trash.request : undefined}
                onRestoreRequest={canTrash ? restoreTrashed : undefined}
              />
            </div>
          )}
          {trash.dialog}
        </>
      ) : coreLoading ? (
        <div className="flex justify-center py-6"><Spinner /></div>
      ) : (
        <p className="text-[var(--text-muted)]">
          {t("admin.plugins.notFound")}
        </p>
      )}
    </div>
  );
}
