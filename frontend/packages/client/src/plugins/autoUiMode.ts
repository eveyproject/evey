// The automatic interface mode. A plugin that provides a screen both as a
// web module and as a native surface may leave the choice to each device:
// the server then lists the web module, with the native surface held
// (PluginInfo.uiMode "auto"), and the device draws the native surface
// instead when it does not hold the module:
//
// - before trying: a television (a set composes a large window on a modest
//   chip, and a page on its home is one more thing the system may kill), a
//   device with little memory (the platform's own flag, or under
//   MIN_TOTAL_MB), or a browser with no WebGL;
// - after trying: a module whose page fell behind on this device (the frame
//   budget's saturation report), remembered for a while
//   (pluginSaturation.ts).
//
// A host that cannot draw native surfaces (the television browser app)
// takes the held module back (SlotFilter.withHeld): nothing else to do.

import type { DeviceProfile } from "@evey/media-caps";
import type { PluginInfo } from "./slotEntries";

/** Below this much memory, a device draws native surfaces in automatic mode. */
export const MIN_TOTAL_MB = 3000;

/** What decides a device before it tries a module. */
export interface DeviceTraits {
  /** The app's device profile: memory, on a phone or a television. */
  profile: DeviceProfile | null;
  /** navigator.deviceMemory, in GiB, where a browser tells it. */
  browserMemoryGb?: number;
  /** Whether a browser can make a WebGL context; undefined off a browser. */
  webgl?: boolean;
  /** The television app. */
  tv?: boolean;
}

/** Why a device does not try a web module in automatic mode. */
export type ShunReason = "tv" | "memory" | "webgl";

/** Why the device should not even try a web module in automatic mode; null when it should. */
export function deviceShunReason(traits: DeviceTraits): ShunReason | null {
  if (traits.tv) return "tv";
  const p = traits.profile;
  if (p && (p.lowRam || (p.totalMb > 0 && p.totalMb < MIN_TOTAL_MB))) return "memory";
  if (typeof traits.browserMemoryGb === "number" && traits.browserMemoryGb > 0 && traits.browserMemoryGb * 1024 < MIN_TOTAL_MB) return "memory";
  return traits.webgl === false ? "webgl" : null;
}

/** Whether the device should not even try a web module in automatic mode. */
export function deviceShunsWebModules(traits: DeviceTraits): boolean {
  return deviceShunReason(traits) !== null;
}

let traits: DeviceTraits | undefined;
let appProfile: DeviceProfile | null = null;
let appIsTv = false;

/**
 * The phone or television app hands its device profile over at start
 * (@evey/media-caps getDeviceProfile): this entry stays free of native
 * modules, for the web. The television app says it is one.
 */
export function setAutoUiDeviceProfile(profile: DeviceProfile | null, opts?: { tv?: boolean }): void {
  appProfile = profile;
  appIsTv = !!opts?.tv;
  traits = undefined;
}

function readTraits(): DeviceTraits {
  if (traits) return traits;
  const profile = appProfile;
  const nav = typeof navigator !== "undefined" ? (navigator as Navigator & { deviceMemory?: number; product?: string }) : undefined;
  const browser = typeof document !== "undefined" && nav?.product !== "ReactNative";
  let webgl: boolean | undefined;
  if (browser) {
    try {
      const canvas = document.createElement("canvas");
      webgl = !!(canvas.getContext("webgl2") || canvas.getContext("webgl"));
    } catch {
      webgl = false;
    }
  }
  traits = { profile, browserMemoryGb: browser ? nav?.deviceMemory : undefined, webgl, tv: appIsTv };
  return traits;
}

/** This device's verdict before any module is tried, read once. */
export function thisDeviceShunsWebModules(): boolean {
  return deviceShunsWebModules(readTraits());
}

/** Why this device does not try web modules; null when it does. */
export function thisDeviceShunReason(): ShunReason | null {
  return deviceShunReason(readTraits());
}

/** Test seam: forget what was read about the device. */
export function resetDeviceTraitsForTests(next?: DeviceTraits): void {
  traits = next;
}

/**
 * The plugin list as this device draws it. A plugin in automatic mode that
 * `drawsNative` names has its dual slots turned around: the held native
 * surfaces are drawn, the web modules of those slots held. Others are
 * returned as they are.
 */
export function applyAutoUiMode(plugins: PluginInfo[], drawsNative: (pluginId: string) => boolean): PluginInfo[] {
  let changed = false;
  const out = plugins.map((p) => {
    const heldSdui = p.held?.sdui ?? [];
    if (p.uiMode !== "auto" || !p.id || heldSdui.length === 0 || !drawsNative(p.id)) return p;
    const dual = new Set(heldSdui.map((s) => s.slot));
    const frontend = p.frontend ?? [];
    changed = true;
    return {
      ...p,
      frontend: frontend.filter((m) => !dual.has(m.slot)),
      sdui: [...(p.sdui ?? []), ...heldSdui],
      held: { frontend: [...(p.held?.frontend ?? []), ...frontend.filter((m) => dual.has(m.slot))], sdui: [] },
    };
  });
  return changed ? out : plugins;
}
