import { useAdminPluginServiceListPlugins } from "@evey/api";
import type { V1Plugin } from "@evey/api";

// Permissions whose settings Evey itself draws on the plugin's admin page
// (/admin/extensions/<id>), whether or not the plugin ships an admin.nav page.
export const CORE_PAGE_PERMISSIONS = ["history.import", "network.lan"] as const;

export function hasCorePage(plugin?: Pick<V1Plugin, "permissions">): boolean {
  return CORE_PAGE_PERMISSIONS.some((p) => plugin?.permissions?.includes(p));
}

export interface CorePagePlugin {
  pluginId: string;
  name: string;
  enabled: boolean;
  historyImport: boolean;
  lan: boolean;
  /** The calls the manifest declares on the LAN destination (lan_routes). */
  lanRoutes: string[];
}

/** The installed plugins that get a core section on their admin page. */
export function useCorePagePlugins(): { plugins: CorePagePlugin[]; isLoading: boolean } {
  const { data, isLoading } = useAdminPluginServiceListPlugins();
  const plugins = (data?.plugins ?? [])
    .filter((p) => p.id && hasCorePage(p))
    .map((p) => ({
      pluginId: p.id!,
      name: p.name || p.id!,
      enabled: !!p.enabled,
      historyImport: !!p.permissions?.includes("history.import"),
      lan: !!p.permissions?.includes("network.lan"),
      lanRoutes: p.lanRoutes ?? [],
    }));
  return { plugins, isLoading };
}
