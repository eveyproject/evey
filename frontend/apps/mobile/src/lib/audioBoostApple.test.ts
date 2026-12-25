import { createRequire } from "node:module";
import { describe, it, expect, vi } from "vitest";

const setEveyAudioBoost = vi.fn((gain: number) => gain > 1);

vi.mock("react-native", () => ({
  Platform: { OS: "ios" },
  NativeModules: {},
}));
// audioBoost reaches the module through require(): seed Node's own cache.
const nodeRequire = createRequire(import.meta.url);
const corePath = nodeRequire.resolve("expo-modules-core");
nodeRequire.cache[corePath] = {
  id: corePath,
  filename: corePath,
  loaded: true,
  exports: {
    requireOptionalNativeModule: (name: string) => (name === "ExpoVideo" ? { setEveyAudioBoost } : null),
  },
} as unknown as NodeJS.Module;

const { canBoostSource, hasAudioBoost, setAudioBoost, releaseAudioBoost } = await import("./audioBoost");

describe("audio boost on iOS", () => {
  it("is offered for a file played directly and never for an HLS stream", () => {
    expect(hasAudioBoost()).toBe(true);
    expect(canBoostSource("file:///var/mobile/Documents/film.mp4")).toBe(true);
    expect(canBoostSource("https://example.test/api/v1/media/1/stream?token=t")).toBe(true);
    expect(canBoostSource("https://example.test/api/v1/media/1/hls/master.m3u8?token=t")).toBe(false);
    expect(canBoostSource(null)).toBe(false);
  });

  it("drives the player's preamp and switches it off on release", async () => {
    expect(await setAudioBoost(2)).toBe(true);
    expect(setEveyAudioBoost).toHaveBeenLastCalledWith(2);
    await releaseAudioBoost();
    expect(setEveyAudioBoost).toHaveBeenLastCalledWith(1);
  });
});
