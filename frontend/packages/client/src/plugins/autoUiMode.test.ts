import { afterEach, describe, expect, it } from "vitest";
import { applyAutoUiMode, deviceShunReason, deviceShunsWebModules, thisDeviceShunReason, resetDeviceTraitsForTests, setAutoUiDeviceProfile, thisDeviceShunsWebModules } from "./autoUiMode";
import type { PluginInfo } from "./slotEntries";

const profile = (totalMb: number, lowRam = false) => ({ lowRam, totalMb, memoryClassMb: 256, liteMode: "auto" as const });

const weather = (uiMode?: string): PluginInfo => ({
  id: "weather",
  frontend: [{ slot: "home.section", src: "dist/index.js" }, { slot: "player.overlay", src: "dist/overlay.js" }],
  sdui: [{ slot: "library.sidebar" }],
  held: { frontend: [], sdui: [{ slot: "home.section" }] },
  uiMode,
});

afterEach(() => resetDeviceTraitsForTests());

describe("deviceShunsWebModules", () => {
  it("shuns them on a device with little memory, by the platform's flag or by its total", () => {
    expect(deviceShunsWebModules({ profile: profile(2048) })).toBe(true);
    expect(deviceShunsWebModules({ profile: profile(8192, true) })).toBe(true);
    expect(deviceShunsWebModules({ profile: profile(6144) })).toBe(false);
  });

  it("shuns them in a browser that says it has little memory, or that has no WebGL", () => {
    expect(deviceShunsWebModules({ profile: null, browserMemoryGb: 2, webgl: true })).toBe(true);
    expect(deviceShunsWebModules({ profile: null, browserMemoryGb: 8, webgl: false })).toBe(true);
    expect(deviceShunsWebModules({ profile: null, browserMemoryGb: 8, webgl: true })).toBe(false);
  });

  it("shuns them on a television, whatever its memory", () => {
    expect(deviceShunReason({ profile: profile(8192), tv: true })).toBe("tv");
    setAutoUiDeviceProfile(profile(8192), { tv: true });
    expect(thisDeviceShunsWebModules()).toBe(true);
    expect(thisDeviceShunReason()).toBe("tv");
    setAutoUiDeviceProfile(profile(8192));
    expect(thisDeviceShunReason()).not.toBe("tv");
  });

  it("says why", () => {
    expect(deviceShunReason({ profile: profile(2048) })).toBe("memory");
    expect(deviceShunReason({ profile: null, browserMemoryGb: 2, webgl: true })).toBe("memory");
    expect(deviceShunReason({ profile: null, webgl: false })).toBe("webgl");
    expect(deviceShunReason({ profile: null, webgl: true })).toBeNull();
  });

  it("tries them where nothing is known", () => {
    expect(deviceShunsWebModules({ profile: null })).toBe(false);
  });

  it("reads the profile the app hands over", () => {
    setAutoUiDeviceProfile(profile(1900));
    expect(thisDeviceShunsWebModules()).toBe(true);
    setAutoUiDeviceProfile(profile(4096));
    resetDeviceTraitsForTests({ profile: profile(4096), webgl: true });
    expect(thisDeviceShunsWebModules()).toBe(false);
  });
});

describe("applyAutoUiMode", () => {
  it("turns a plugin's dual slots around on a device that draws it natively, its other slots kept", () => {
    const [p] = applyAutoUiMode([weather("auto")], () => true);
    expect(p.frontend).toEqual([{ slot: "player.overlay", src: "dist/overlay.js" }]);
    expect(p.sdui).toEqual([{ slot: "library.sidebar" }, { slot: "home.section" }]);
    expect(p.held).toEqual({ frontend: [{ slot: "home.section", src: "dist/index.js" }], sdui: [] });
  });

  it("leaves the list as it is where the device holds the module, and for a plugin not in automatic mode", () => {
    const list = [weather("auto"), weather()];
    expect(applyAutoUiMode(list, () => false)).toBe(list);
    const [, other] = applyAutoUiMode(list, () => true);
    expect(other).toBe(list[1]);
  });

  it("decides plugin by plugin", () => {
    const a = { ...weather("auto"), id: "a" };
    const b = { ...weather("auto"), id: "b" };
    const [pa, pb] = applyAutoUiMode([a, b], (id) => id === "b");
    expect(pa).toBe(a);
    expect(pb.sdui?.map((s) => s.slot)).toContain("home.section");
  });
});
