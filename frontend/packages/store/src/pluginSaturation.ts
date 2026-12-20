import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";
import { lazyZustandStorage, registerPersistedStore } from "./storage";

// The plugins whose web module this DEVICE could not keep up with. A plugin
// in automatic interface mode is drawn with its native surface here from
// then on. A property of the device, like the data saver: it lives in local
// storage, never in a profile. Forgotten after a while, so a device that
// got faster (an update, a lighter plugin) is tried again.
export const SATURATION_MEMORY_MS = 14 * 24 * 60 * 60 * 1000;

interface PluginSaturationState {
  /** Plugin id to when its module was found falling behind, in milliseconds. */
  saturated: Record<string, number>;
  markSaturated: (pluginId: string, at?: number) => void;
  clearSaturated: () => void;
}

export const usePluginSaturationStore = create<PluginSaturationState>()(
  persist(
    (set) => ({
      saturated: {},
      markSaturated: (pluginId, at = Date.now()) => {
        if (!pluginId) return;
        set((s) => (isPluginSaturated(s.saturated, pluginId, at) ? s : { saturated: { ...s.saturated, [pluginId]: at } }));
      },
      clearSaturated: () => set({ saturated: {} }),
    }),
    { name: "evey-plugin-saturation", storage: createJSONStorage(() => lazyZustandStorage) },
  ),
);
registerPersistedStore(usePluginSaturationStore);

/** Whether the device fell behind on this plugin's module lately. */
export function isPluginSaturated(saturated: Record<string, number>, pluginId: string, now = Date.now()): boolean {
  const at = saturated[pluginId];
  return typeof at === "number" && now - at < SATURATION_MEMORY_MS;
}
