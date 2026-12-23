import { NativeModules, Platform } from "react-native";
import { MAX_BOOST_GAIN } from "./volumePolicy";

interface AudioBoostNative {
  setBoost(gain: number): Promise<boolean>;
  release(): Promise<void>;
}

// The preamp lives in the player on both systems (expo-video patch). On iOS
// the player answers for it itself; a build without it has no boost.
function appleNative(): AudioBoostNative | undefined {
  try {
    // Required here: expo-modules-core needs the native runtime at load.
    const core = require("expo-modules-core") as {
      requireOptionalNativeModule<T>(name: string): T | null;
    };
    const video = core.requireOptionalNativeModule<{ setEveyAudioBoost?(gain: number): boolean }>("ExpoVideo");
    const setGain = video?.setEveyAudioBoost?.bind(video);
    if (!setGain) return undefined;
    return {
      setBoost: async (gain) => setGain(gain),
      release: async () => {
        setGain(1);
      },
    };
  } catch {
    return undefined;
  }
}

// Android sets the gain of the player's own preamp (see AudioBoostModule.kt).
const native: AudioBoostNative | undefined =
  Platform.OS === "android"
    ? (NativeModules.AudioBoost as AudioBoostNative | undefined)
    : Platform.OS === "ios"
      ? appleNative()
      : undefined;

// GAIN_STEP is the smallest change worth touching a LIVE audio effect for. 5% of
// gain is inaudible; re-arming the effect is not.
const GAIN_STEP = 0.05;

// target is the last gain handed to the native side (in flight or landed),
// null when nothing has been since the last release. Changes are measured
// against it, not against what has landed: a drag back under 100% while a
// boosted value is still on its way must still send "off". Everything at or
// below 1.0 collapses to the single OFF state.
let target: number | null = null;
let inFlight: Promise<boolean> | null = null;
let pending: number | null = null;
// Bumped by every release: a call still on its way belongs to the player that
// was released and must not record itself afterwards.
let generation = 0;

function normalize(gain: number): number {
  if (!Number.isFinite(gain)) return 1;
  return gain <= 1 ? 1 : Math.min(gain, MAX_BOOST_GAIN);
}

function worthApplying(next: number): boolean {
  if (target === null) return true;
  if (next <= 1) return target > 1; // leaving the boosted zone: exactly once
  return Math.abs(next - target) >= GAIN_STEP;
}

/** Test seam: the module-level state would otherwise leak between cases. */
export function _resetAudioBoostForTest(): void {
  target = null;
  inFlight = null;
  pending = null;
  generation += 1;
}

/** False where nothing can amplify: the bar then stops at 100%. */
export function hasAudioBoost(): boolean {
  return !!native;
}

/**
 * Whether what is being played can be amplified. iOS hands the decoded
 * samples over for a file played directly, local or remote, and never for an
 * HLS stream: the bar stops at 100% there.
 */
export function canBoostSource(uri: string | null | undefined): boolean {
  if (!native) return false;
  if (Platform.OS !== "ios") return true;
  return !!uri && !uri.includes(".m3u8");
}

async function drain(): Promise<boolean> {
  const gen = generation;
  let result = false;
  while (pending !== null && gen === generation) {
    const next = pending;
    pending = null;
    try {
      result = await native!.setBoost(next);
    } catch {
      // The device has no effect support, or the effect died. Forget the
      // state so a later attempt is not skipped as a no-op, and report "not
      // boosting" so the caller can stay at 100%.
      if (gen === generation) target = null;
      result = false;
    }
  }
  if (gen === generation) inFlight = null;
  return result;
}

/**
 * Amplify above 100%: 1.0 = off, MAX_BOOST_GAIN at the top of the bar. Returns whether the boost is on -
 * false where nothing can amplify.
 *
 * Coalesced: the volume bar and the vertical swipe fire ~60 times a second,
 * and each call used to re-arm a live audio effect (sound broke up on a
 * tablet). Skip a change too small to hear, never overlap native
 * calls, always finish on the value asked last.
 */
export async function setAudioBoost(gain: number): Promise<boolean> {
  if (!native) return false;
  const next = normalize(gain);
  if (!worthApplying(next)) return target !== null && target > 1;
  target = next;
  pending = next;
  if (inFlight) return inFlight;
  inFlight = drain();
  return inFlight;
}

export async function releaseAudioBoost(): Promise<void> {
  generation += 1;
  target = null;
  pending = null;
  inFlight = null;
  if (!native) return;
  try {
    await native.release();
  } catch {
    /* effect already gone */
  }
}
