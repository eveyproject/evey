import { beforeEach, describe, expect, it } from "vitest";
import { isPluginSaturated, SATURATION_MEMORY_MS, usePluginSaturationStore } from "./pluginSaturation";

beforeEach(() => usePluginSaturationStore.getState().clearSaturated());

describe("plugin saturation", () => {
  it("remembers a plugin the device fell behind on, for a while", () => {
    usePluginSaturationStore.getState().markSaturated("weather", 1000);
    const { saturated } = usePluginSaturationStore.getState();
    expect(isPluginSaturated(saturated, "weather", 2000)).toBe(true);
    expect(isPluginSaturated(saturated, "other", 2000)).toBe(false);
    expect(isPluginSaturated(saturated, "weather", 1000 + SATURATION_MEMORY_MS)).toBe(false);
  });

  it("keeps the first mark while it holds, and marks again once it has lapsed", () => {
    const store = usePluginSaturationStore.getState();
    store.markSaturated("weather", 1000);
    store.markSaturated("weather", 5000);
    expect(usePluginSaturationStore.getState().saturated.weather).toBe(1000);
    store.markSaturated("weather", 1000 + SATURATION_MEMORY_MS + 1);
    expect(usePluginSaturationStore.getState().saturated.weather).toBe(1000 + SATURATION_MEMORY_MS + 1);
  });
});
