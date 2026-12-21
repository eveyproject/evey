import { useCallback, useEffect, useRef } from "react";
import { useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { eveyFetch, getAdminPluginServiceListPluginsQueryKey } from "@evey/api";
import { useAuthStore } from "@evey/store";
import { applyAutoUiMode, thisDeviceShunsWebModules } from "./autoUiMode";
import { isPluginSaturated, usePluginSaturation } from "./pluginSaturation";
import { reportUiChoices } from "./uiChoiceReporter";

export interface PluginFrontModule {
  slot: string;
  src: string;
}

/** One slot a plugin fills with a server-driven UI surface (the manifest's sdui list). */
export interface PluginSduiSurface {
  slot: string;
}

export interface PluginInfo {
  id: string;
  name?: string;
  version?: string;
  // enabled is absent from the public /api/v1/plugins response (only
  // enabled+running plugins are returned), so treat it as optional.
  // When present (legacy admin response), the filter below still applies.
  enabled?: boolean;
  frontend?: PluginFrontModule[];
  /** Slots drawn natively from a document the plugin's backend provides, with no frame. */
  sdui?: PluginSduiSurface[];
  /**
   * The other half of the slots the plugin declares both as a web module and
   * as a native surface. `frontend` and `sdui` carry the one the plugin's UI
   * mode chooses, so a slot is never drawn twice; `held` carries the one left
   * out, for a host that cannot draw the chosen kind (SlotFilter.withHeld).
   */
  held?: { frontend?: PluginFrontModule[]; sdui?: PluginSduiSurface[] };
  /**
   * "auto": each device decides between the web module and the held native
   * surface (autoUiMode.ts). Absent otherwise.
   */
  uiMode?: string;
  capabilities?: string[];
  // grpc-gateway protojson emits camelCase by default (webRoot, externalFetch)
  // - accept both snake_case and camelCase to stay robust against gateway
  // configuration quirks.
  web_root?: string;
  webRoot?: string;
  external_fetch?: string[];
  externalFetch?: string[];
  /** Granted permissions the host enforces itself (media.trash, media.request, media.merge). */
  hostPermissions?: string[];
}

export interface ListPluginsResponse {
  plugins?: PluginInfo[];
}

export interface SlotEntry {
  pluginId: string;
  /** Display name (manifest name), falling back to the id. */
  name: string;
  /** The manifest version, when the server sends it. */
  version?: string;
  /** Asset path relative to the plugin's web_root, ready for the host's src. */
  entryPath: string;
  externalFetch: string[];
  /** Granted permissions the host enforces itself: media.trash offers evey.media.trash, media.request offers evey.media.request, media.merge offers evey.media.mergeSeries. */
  hostPermissions: string[];
  /**
   * The plugin fills the slot with a server-driven UI surface and no frame:
   * there is no module to load (entryPath is empty), the host draws the
   * surface. Only usePluginSlotEntries answers such an entry.
   */
  native?: boolean;
}

export interface SlotFilter {
  /** Only the plugin with this id (a home row placed by the customise order). */
  pluginId?: string;
  /** Skip these plugins (the home renders them elsewhere, at their own position). */
  excludeRegistered?: Set<string>;
  /**
   * Also list the web modules the plugin's UI mode holds back in favour of a
   * native surface. For a host that draws frames only: without it, a slot
   * declared both ways and set to native would show nothing there.
   */
  withHeld?: boolean;
}

/** The query every plugin surface shares (home rows, slots, the customise panel). */
export const PLUGIN_LIST_QUERY_KEY = ["/api/v1/plugins"] as const;

/**
 * After an admin installs, removes, enables, disables or updates a plugin:
 * the admin list and every viewer surface reload. The viewer list counts as
 * fresh for a minute, so refreshing the admin list alone left the home of the
 * very tab that installed a plugin without it until a reload.
 */
export function refreshPluginLists(queryClient: QueryClient): Promise<void> {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: getAdminPluginServiceListPluginsQueryKey() }),
    queryClient.invalidateQueries({ queryKey: PLUGIN_LIST_QUERY_KEY }),
  ]).then(() => undefined);
}

/** How often the admin list is asked again while a plugin is still starting. */
export const PLUGIN_SETTLING_POLL_MS = 2000;

interface PluginState {
  id?: string;
  state?: string;
}

/**
 * The admin list's refetch interval: a plugin still starting is asked about
 * again until it runs or fails. The list was only read right after the admin's
 * action, so a plugin slower than that kept "Starting" until a reload.
 */
export function pluginSettlingInterval(plugins: ReadonlyArray<PluginState> | undefined): number | false {
  return (plugins ?? []).some((p) => p.state === "PLUGIN_STATE_INITIALIZING") ? PLUGIN_SETTLING_POLL_MS : false;
}

function pluginStatesSignature(plugins: ReadonlyArray<PluginState>): string {
  return plugins.map((p) => `${p.id ?? ""}:${p.state ?? ""}`).sort().join("|");
}

/**
 * Reloads the viewer list when a plugin of the admin list changes state. Only
 * running plugins are in the viewer list, so the slots of one that has just
 * finished starting (its own config panel among them) appear without a reload.
 * Pass the list as fetched: undefined while it loads.
 */
export function useViewerListFollowsPluginStates(plugins: ReadonlyArray<PluginState> | undefined): void {
  const queryClient = useQueryClient();
  const signature = plugins === undefined ? null : pluginStatesSignature(plugins);
  const seen = useRef<string | null>(null);
  useEffect(() => {
    if (signature === null) return;
    if (seen.current !== null && seen.current !== signature) {
      void queryClient.invalidateQueries({ queryKey: PLUGIN_LIST_QUERY_KEY });
    }
    seen.current = signature;
  }, [signature, queryClient]);
}

/** How long a failed plugin list waits before it asks the server again. */
export const PLUGIN_LIST_ERROR_RETRY_MS = 30_000;

export function usePluginList() {
  const isAuthenticated = useAuthStore((s) => !!s.accessToken);
  // A plugin left to each device is drawn natively on one that shuns web
  // modules, or that fell behind on this plugin's module.
  const saturated = usePluginSaturation();
  const select = useCallback(
    (data: ListPluginsResponse): ListPluginsResponse => {
      if (!data?.plugins?.some((p) => p.uiMode === "auto")) return data;
      const shuns = thisDeviceShunsWebModules();
      return { ...data, plugins: applyAutoUiMode(data.plugins ?? [], (id) => shuns || isPluginSaturated(saturated, id)) };
    },
    [saturated],
  );
  const query = useQuery<ListPluginsResponse, Error, ListPluginsResponse>({
    select,
    queryKey: PLUGIN_LIST_QUERY_KEY,
    queryFn: () => eveyFetch<ListPluginsResponse>({ url: "/api/v1/plugins", method: "GET" }),
    staleTime: 60_000,
    enabled: isAuthenticated,
    // A list that failed once (a phone out of coverage when the screen
    // opened) is asked for again until it answers. Nothing else refetches it
    // on a screen that stays open, such as the player.
    refetchInterval: (query) => (query.state.status === "error" ? PLUGIN_LIST_ERROR_RETRY_MS : false),
  });
  // What this device draws for the plugins left to it, said to the server
  // when it changes (uiChoiceReporter.ts).
  const drawn = query.data?.plugins;
  useEffect(() => {
    if (drawn) void reportUiChoices(drawn);
  }, [drawn]);
  return query;
}

// Slots drawn over a playing video. A failure there, of the list or of a
// module, is never written on the picture: the viewer cannot act on it.
const SLOTS_OVER_PLAYBACK = new Set(["player.overlay"]);

/** Whether a plugin failure in `slot` stays off the screen. */
export function slotHidesErrors(slot: string): boolean {
  return SLOTS_OVER_PLAYBACK.has(slot);
}

/**
 * Strips the manifest's web_root prefix from a module src so the path is
 * relative to the assets base: web_root "dist" + src "dist/index.js" is served
 * at /assets/index.js.
 */
export function entryPathFor(src: string, webRoot: string): string {
  let entry = src;
  if (webRoot && webRoot !== ".") {
    const prefix = webRoot.endsWith("/") ? webRoot : webRoot + "/";
    if (entry.startsWith(prefix)) entry = entry.slice(prefix.length);
    else if (entry === webRoot) entry = "";
  }
  return entry;
}

/**
 * The enabled+running plugins that mount a frontend module in `slot`, with
 * their display name and resolved entry path. Pure: the three hosts (iframe,
 * WebView on the phone, WebView on the TV) used to each carry this loop.
 */
export function resolveSlotEntries(plugins: PluginInfo[] | undefined, slot: string, filter: SlotFilter = {}): SlotEntry[] {
  const entries: SlotEntry[] = [];
  for (const p of plugins ?? []) {
    if (p.enabled === false || !p.id) continue;
    if (filter.pluginId && p.id !== filter.pluginId) continue;
    if (filter.excludeRegistered?.has(p.id)) continue;
    const webRoot = p.webRoot ?? p.web_root ?? "";
    const externalFetch = p.externalFetch ?? p.external_fetch ?? [];
    const modules = filter.withHeld ? [...(p.frontend ?? []), ...(p.held?.frontend ?? [])] : (p.frontend ?? []);
    for (const mod of modules) {
      if (mod.slot !== slot) continue;
      entries.push({ pluginId: p.id, name: p.name || p.id, version: p.version, entryPath: entryPathFor(mod.src, webRoot), externalFetch, hostPermissions: p.hostPermissions ?? [] });
    }
  }
  return entries;
}

/**
 * Whether a plugin shows something in `slot`, as a frame or as a server-driven
 * UI surface. What a list of the plugins of a slot (the home rows a profile
 * orders, say) filters on.
 */
export function pluginFillsSlot(plugin: { frontend?: { slot?: string }[]; sdui?: { slot?: string }[] }, slot: string): boolean {
  return (plugin.frontend ?? []).some((m) => m.slot === slot) || (plugin.sdui ?? []).some((s) => s.slot === slot);
}

/** One plugin that fills a slot with a server-driven UI surface. */
export interface SduiSlotEntry {
  pluginId: string;
  /** Display name (manifest name), falling back to the id. */
  name: string;
  version?: string;
}

/**
 * The enabled+running plugins that fill `slot` with a server-driven UI
 * surface. A host draws them after the slot's frames, from the document of
 * GET /api/v1/plugins/{id}/sdui/{slot}. Pure, like resolveSlotEntries.
 */
export function resolveSduiEntries(plugins: PluginInfo[] | undefined, slot: string, filter: SlotFilter = {}): SduiSlotEntry[] {
  const entries: SduiSlotEntry[] = [];
  for (const p of plugins ?? []) {
    if (p.enabled === false || !p.id) continue;
    if (filter.pluginId && p.id !== filter.pluginId) continue;
    if (filter.excludeRegistered?.has(p.id)) continue;
    if ((p.sdui ?? []).some((s) => s.slot === slot)) entries.push({ pluginId: p.id, name: p.name || p.id, version: p.version });
  }
  return entries;
}

/**
 * The plugins that fill the slot, as a hook - what a menu reads to list
 * them (the admin.nav pages, the settings of each plugin, a plugin's own
 * config panel). A plugin that fills the slot with a native surface alone
 * is listed too, after the frames, marked `native`.
 */
export function usePluginSlotEntries(slot: string): SlotEntry[] {
  const { data } = usePluginList();
  const frames = resolveSlotEntries(data?.plugins, slot);
  const framed = new Set(frames.map((e) => e.pluginId));
  const native = resolveSduiEntries(data?.plugins, slot).filter((e) => !framed.has(e.pluginId));
  if (native.length === 0) return frames;
  return [...frames, ...native.map((e) => ({ pluginId: e.pluginId, name: e.name, version: e.version, entryPath: "", externalFetch: [], hostPermissions: [], native: true }))];
}
