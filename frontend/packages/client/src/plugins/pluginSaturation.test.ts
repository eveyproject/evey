import { beforeEach, describe, expect, it } from "vitest";
import { isPluginSaturated, markPluginSaturated, resetPluginSaturationForTests, SATURATION_FIRST_MS, SATURATION_MEMORY_MS } from "./pluginSaturation";
import { renderHook, act } from "@testing-library/react";
import { usePluginSaturation } from "./pluginSaturation";

beforeEach(() => {
  resetPluginSaturationForTests();
  localStorage.clear();
});

describe("plugin saturation", () => {
  it("holds a mark until its time", () => {
    expect(isPluginSaturated({ weather: 3000 }, "weather", 2000)).toBe(true);
    expect(isPluginSaturated({ weather: 3000 }, "other", 2000)).toBe(false);
    expect(isPluginSaturated({ weather: 3000 }, "weather", 3000)).toBe(false);
  });

  it("holds a first mark for a day, keeps it in local storage, and keeps it while it holds", () => {
    const { result } = renderHook(() => usePluginSaturation());
    act(() => markPluginSaturated("weather", 1000));
    expect(result.current).toEqual({ weather: 1000 + SATURATION_FIRST_MS });
    act(() => markPluginSaturated("weather", 5000));
    expect(result.current).toEqual({ weather: 1000 + SATURATION_FIRST_MS });
    expect(JSON.parse(localStorage.getItem("evey-plugin-saturation-v2") ?? "{}")).toEqual({
      until: { weather: 1000 + SATURATION_FIRST_MS },
      last: { weather: 1000 },
    });
  });

  it("holds the mark of a device that falls behind again for much longer", () => {
    const { result } = renderHook(() => usePluginSaturation());
    act(() => markPluginSaturated("weather", 1000));
    const again = 1000 + SATURATION_FIRST_MS + 60_000;
    expect(isPluginSaturated(result.current, "weather", again)).toBe(false);
    act(() => markPluginSaturated("weather", again));
    expect(result.current).toEqual({ weather: again + SATURATION_MEMORY_MS });
  });

  it("starts over with a short mark once the device kept up for long", () => {
    const { result } = renderHook(() => usePluginSaturation());
    act(() => markPluginSaturated("weather", 1000));
    const later = 1000 + SATURATION_MEMORY_MS + 1;
    act(() => markPluginSaturated("weather", later));
    expect(result.current).toEqual({ weather: later + SATURATION_FIRST_MS });
  });

  it("reads the marks kept by an earlier session", async () => {
    const until = Date.now() + 60_000;
    localStorage.setItem("evey-plugin-saturation-v2", JSON.stringify({ until: { weather: until, junk: "x" }, last: { weather: until - 1 } }));
    const { result } = renderHook(() => usePluginSaturation());
    await act(async () => {});
    expect(result.current).toEqual({ weather: until });
  });
});
