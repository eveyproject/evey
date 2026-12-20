// The plugins whose web module this DEVICE could not keep up with
// (frameBudget.ts reports it). A plugin in automatic interface mode is drawn
// with its native surface here from then on (autoUiMode.ts). A property of
// the device, like the data saver: kept in the app's local storage, never in
// a profile. Forgotten after a while, so a device that got faster (an update,
// a lighter plugin) is tried again.

import { useSyncExternalStore } from "react";
import { getZustandStorage } from "@evey/store";

export const SATURATION_MEMORY_MS = 14 * 24 * 60 * 60 * 1000;
const STORAGE_KEY = "evey-plugin-saturation";

let marks: Readonly<Record<string, number>> = {};
let loaded = false;
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((l) => l());

// The storage is read at call time: on a phone it is wired after the
// modules load, and a screen test may stand in for @evey/store without it.
function storage() {
  try {
    return getZustandStorage();
  } catch {
    return null;
  }
}

async function load(): Promise<void> {
  if (loaded) return;
  loaded = true;
  try {
    const raw = await storage()?.getItem(STORAGE_KEY);
    const stored = raw ? (JSON.parse(raw) as unknown) : null;
    if (!stored || typeof stored !== "object") return;
    const next: Record<string, number> = {};
    for (const [id, at] of Object.entries(stored as Record<string, unknown>)) if (typeof at === "number") next[id] = at;
    marks = { ...next, ...marks };
    emit();
  } catch {
    // Nothing kept, or unreadable: the device tries the modules again.
  }
}

/** Whether the device fell behind on this plugin's module lately. */
export function isPluginSaturated(saturated: Readonly<Record<string, number>>, pluginId: string, now = Date.now()): boolean {
  const at = saturated[pluginId];
  return typeof at === "number" && now - at < SATURATION_MEMORY_MS;
}

/** Remembers that the device fell behind on this plugin's module. */
export function markPluginSaturated(pluginId: string, at = Date.now()): void {
  if (!pluginId || isPluginSaturated(marks, pluginId, at)) return;
  marks = { ...marks, [pluginId]: at };
  emit();
  try {
    void storage()?.setItem(STORAGE_KEY, JSON.stringify(marks));
  } catch {
    // Kept for this session only.
  }
}

/** The marks, as a hook: a new mark draws the plugin again. */
export function usePluginSaturation(): Readonly<Record<string, number>> {
  void load();
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => marks,
    () => marks,
  );
}

/** Test seam: forget every mark, kept or not. */
export function resetPluginSaturationForTests(): void {
  marks = {};
  loaded = false;
}
