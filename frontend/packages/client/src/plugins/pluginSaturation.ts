// The plugins whose web module this DEVICE could not keep up with
// (frameBudget.ts reports it). A plugin in automatic interface mode is drawn
// with its native surface here from then on (autoUiMode.ts). A property of
// the device, like the data saver: kept in the app's local storage, never in
// a profile. Forgotten after a while, so a device that got faster (an update,
// a lighter plugin) is tried again: after a day the first time, since one
// bad moment (a phone saving its battery, a busy start) is not the device;
// for longer when it falls behind again.

import { useSyncExternalStore } from "react";
import { getZustandStorage } from "@evey/store";

/** How long a first mark holds. */
export const SATURATION_FIRST_MS = 24 * 60 * 60 * 1000;
/** How long a mark holds on a device that fell behind before, and how long that is remembered. */
export const SATURATION_MEMORY_MS = 14 * 24 * 60 * 60 * 1000;
// v2: each mark is the time it holds until, with the time it was made.
const STORAGE_KEY = "evey-plugin-saturation-v2";

interface Kept {
  /** When each plugin's mark stops holding. */
  until: Record<string, number>;
  /** When the device last fell behind on each plugin. */
  last: Record<string, number>;
}

/** The marks: for each plugin, the time its mark holds until. */
let marks: Readonly<Record<string, number>> = {};
let last: Record<string, number> = {};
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
    const stored = raw ? (JSON.parse(raw) as Partial<Kept> | null) : null;
    if (!stored || typeof stored !== "object") return;
    const numbers = (o: unknown) => {
      const out: Record<string, number> = {};
      if (o && typeof o === "object") for (const [id, at] of Object.entries(o)) if (typeof at === "number") out[id] = at;
      return out;
    };
    marks = { ...numbers(stored.until), ...marks };
    last = { ...numbers(stored.last), ...last };
    emit();
  } catch {
    // Nothing kept, or unreadable: the device tries the modules again.
  }
}

/** Whether the device fell behind on this plugin's module lately: its mark still holds. */
export function isPluginSaturated(saturated: Readonly<Record<string, number>>, pluginId: string, now = Date.now()): boolean {
  const until = saturated[pluginId];
  return typeof until === "number" && now < until;
}

/** Remembers that the device fell behind on this plugin's module. */
export function markPluginSaturated(pluginId: string, at = Date.now()): void {
  if (!pluginId || isPluginSaturated(marks, pluginId, at)) return;
  const before = last[pluginId];
  const again = typeof before === "number" && at - before < SATURATION_MEMORY_MS;
  marks = { ...marks, [pluginId]: at + (again ? SATURATION_MEMORY_MS : SATURATION_FIRST_MS) };
  last = { ...last, [pluginId]: at };
  emit();
  try {
    const kept: Kept = { until: { ...marks }, last };
    void storage()?.setItem(STORAGE_KEY, JSON.stringify(kept));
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
  last = {};
  loaded = false;
}
