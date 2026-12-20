import { beforeEach, describe, expect, it } from "vitest";
import { isPluginSaturated, markPluginSaturated, resetPluginSaturationForTests, SATURATION_MEMORY_MS } from "./pluginSaturation";
import { renderHook, act } from "@testing-library/react";
import { usePluginSaturation } from "./pluginSaturation";

beforeEach(() => {
  resetPluginSaturationForTests();
  localStorage.clear();
});

describe("plugin saturation", () => {
  it("remembers a plugin the device fell behind on, for a while", () => {
    expect(isPluginSaturated({ weather: 1000 }, "weather", 2000)).toBe(true);
    expect(isPluginSaturated({ weather: 1000 }, "other", 2000)).toBe(false);
    expect(isPluginSaturated({ weather: 1000 }, "weather", 1000 + SATURATION_MEMORY_MS)).toBe(false);
  });

  it("hands a new mark to the hook, keeps it in local storage, and keeps the first one while it holds", () => {
    const { result } = renderHook(() => usePluginSaturation());
    act(() => markPluginSaturated("weather", 1000));
    expect(result.current).toEqual({ weather: 1000 });
    act(() => markPluginSaturated("weather", 5000));
    expect(result.current).toEqual({ weather: 1000 });
    expect(JSON.parse(localStorage.getItem("evey-plugin-saturation") ?? "{}")).toEqual({ weather: 1000 });
  });

  it("reads the marks kept by an earlier session", async () => {
    localStorage.setItem("evey-plugin-saturation", JSON.stringify({ weather: Date.now(), junk: "x" }));
    const { result } = renderHook(() => usePluginSaturation());
    await act(async () => {});
    expect(Object.keys(result.current)).toEqual(["weather"]);
  });
});
