// What each device draws for a plugin left to it (automatic interface mode,
// autoUiMode.ts): the web module or the native surface, and why. The choice
// is made in the client, so the server would never know; the host says it
// once, and again when it changes, and it lands in the plugin's own log:
// "what runs on this device" has its answer there.

import { eveyFetch } from "@evey/api";
import { getZustandStorage } from "@evey/store";
import { clientLogger } from "../log";
import { thisDeviceShunReason, type ShunReason } from "./autoUiMode";
import type { PluginInfo } from "./slotEntries";

const log = clientLogger("plugin");

/** Why a device draws what it draws: its kind, its means, what it measured, or nothing against the module. */
export type UiChoiceReason = ShunReason | "saturation" | "capable" | "host";

export interface UiChoice {
  ui: "web" | "native";
  reason: UiChoiceReason;
}

export interface UiChoiceHost {
  surface: "tv" | "mobile" | "web";
  /** The app's JavaScript bundle: its update id, or the app's version. */
  jsVersion?: string;
  /** False on a host that cannot draw native surfaces and takes the held module back. */
  nativeSurfaces?: boolean;
}

/** An app's bundle, as the reports name it: the app's version, then the update it runs when it is not the one it shipped with. */
export function jsBundleVersion(appVersion: string | undefined, updateId: string | null | undefined): string {
  const update = updateId ? updateId.replace(/[^0-9A-Za-z]/g, "").slice(0, 8) : "";
  return [appVersion ?? "", update].filter(Boolean).join("+");
}

let host: UiChoiceHost = { surface: "web" };

/** The app says what it is, once at start. A browser needs not. */
export function setUiChoiceHost(next: UiChoiceHost): void {
  host = next;
}

/** What this device draws for a plugin of the list as usePluginList returns it; null when the choice is not the device's. */
export function uiChoiceOf(p: PluginInfo, shun: ShunReason | null = thisDeviceShunReason()): UiChoice | null {
  if (p.uiMode !== "auto") return null;
  const heldNative = (p.held?.sdui ?? []).length > 0;
  const heldWeb = (p.held?.frontend ?? []).length > 0;
  if (!heldNative && !heldWeb) return null;
  if (host.nativeSurfaces === false) return { ui: "web", reason: "host" };
  if (heldNative) return { ui: "web", reason: "capable" };
  return { ui: "native", reason: shun ?? "saturation" };
}

const STORAGE_KEY = "evey-plugin-ui-reported";
let said: Record<string, string> = {};
let loaded: Promise<void> | null = null;

function storage() {
  try {
    return getZustandStorage();
  } catch {
    return null;
  }
}

function load(): Promise<void> {
  loaded ??= (async () => {
    try {
      const raw = await storage()?.getItem(STORAGE_KEY);
      const stored = raw ? (JSON.parse(raw) as unknown) : null;
      if (!stored || typeof stored !== "object") return;
      for (const [id, sig] of Object.entries(stored)) if (typeof sig === "string" && !(id in said)) said[id] = sig;
    } catch {
      // Nothing kept: the choice is said again.
    }
  })();
  return loaded;
}

const defaultSend = (pluginId: string, body: Record<string, unknown>) =>
  eveyFetch({ url: `/api/v1/plugins/${encodeURIComponent(pluginId)}/client-report`, method: "POST", data: body });

/**
 * Says to the server what this device draws for each plugin left to it,
 * when that is not what it last said (kept across sessions): a first sight,
 * a new plugin version, a new app bundle, a device that fell behind.
 */
export async function reportUiChoices(
  plugins: ReadonlyArray<PluginInfo>,
  send: (pluginId: string, body: Record<string, unknown>) => Promise<unknown> = defaultSend,
): Promise<void> {
  const due: { p: PluginInfo; choice: UiChoice; sig: string }[] = [];
  for (const p of plugins) {
    const choice = p.id ? uiChoiceOf(p) : null;
    if (!choice) continue;
    const sig = [host.surface, p.version ?? "", choice.ui, choice.reason, host.jsVersion ?? ""].join("|");
    if (said[p.id] !== sig) due.push({ p, choice, sig });
  }
  if (due.length === 0) return;
  await load();
  let kept = false;
  for (const { p, choice, sig } of due) {
    if (said[p.id] === sig) continue;
    // Said now, sent or not: a server that predates the report is not asked at every list.
    said[p.id] = sig;
    log.info(`ui: ${p.id}${p.version ? `@${p.version}` : ""} ${host.surface}: ${choice.ui} (${choice.reason})`);
    try {
      await send(p.id, {
        kind: "ui",
        surface: host.surface,
        version: p.version ?? "",
        ui: choice.ui,
        reason: choice.reason,
        jsVersion: host.jsVersion ?? "",
      });
      kept = true;
    } catch {
      // Not kept: said again in a later session.
      continue;
    }
  }
  if (!kept) return;
  try {
    void storage()?.setItem(STORAGE_KEY, JSON.stringify(said));
  } catch {
    // Kept for this session only.
  }
}

/** Test seam: forget what was said and who the host is. */
export function resetUiChoiceReporterForTests(): void {
  said = {};
  loaded = null;
  host = { surface: "web" };
}
