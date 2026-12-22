import { NativeModules, Platform } from "react-native";
import type { VideoCapsReport } from "./videoCapsReport";
import { checkPlaybackDecoder, declarableAudioCodecs, displaySupportsDolbyVision, displaySupportsHdr, getAudioProbe, getDisplayHdrTypes, getMaxH264Level, getPlayerAudioDecoders, getVideoDecoderLimits, type AudioProbe, type DecoderCheck, type VideoDecoderLimits } from "@evey/media-caps";
import { clientLogger } from "../log";
import { canonicalAudioCodec } from "../lib/audioCodec";

const log = clientLogger("deviceCodecs");

interface MediaCapsNative {
  getSupportedAudioCodecs(): Promise<string[]>;
  getHdrTypes?(): Promise<string[]>;
}

// Every Android device (phone, tablet, TV box) decodes these in software
// (AOSP bundled decoders) - the safe floor when no probe answers. Deliberately
// NO ac3/eac3/dts/truehd: the family is declared only on evidence from the
// sink probe below. A direct-played track the device can't decode plays the
// video SILENT, with nothing surfaced anywhere for a user or an operator to
// diagnose. Declaring less only costs a server-side audio-only transcode
// (video stays copy), cheap even on the weak-NAS hardware this project
// targets - unlike an undiagnosable silent movie.
export const ANDROID_BASELINE = ["aac", "mp3", "opus", "flac", "vorbis"];

// AVPlayer decodes AC-3/E-AC-3 on every iOS/tvOS device we support; it can't
// demux mkv anyway so the exotic codecs never reach it outside mp4/hls.
export const APPLE_CODECS = ["aac", "mp3", "flac", "ac3", "eac3"];

// The names the TV app grew up with; same lists.
export const ANDROID_TV_BASELINE = ANDROID_BASELINE;
export const APPLE_TV_CODECS = APPLE_CODECS;

const BASELINE = Platform.OS === "android" ? ANDROID_BASELINE : APPLE_CODECS;

// Legacy old-bridge probe (apps/mobile's MediaCapsModule.kt). The TV project
// ships no such module - the Expo module behind getAudioProbe() is the one
// that does - but the lookup stays so both builds read the same code.
// Optional chaining on NativeModules (not just `.MediaCaps`) also tolerates
// the minimal test double in src/test/__mocks__/react-native.ts.
const native: MediaCapsNative | undefined =
  Platform.OS === "android"
    ? ((NativeModules as Record<string, unknown> | undefined)?.MediaCaps as
        | MediaCapsNative
        | undefined)
    : undefined;

let current: string[] = BASELINE;
// Codecs the player itself failed to decode in this run of the app, whatever
// the probe said: kept out of every later declaration so the server re-encodes
// them instead of handing them over again.
const refused = new Set<string>();
let playerCodecs: string[] = [];
// What the declaration was resolved from, kept to resolve it again without
// the player's decoders.
let resolvedFrom: { outcome: AudioProbeOutcome; sink: AudioProbe | null } | null = null;
let resolveVideoCaps: (r: VideoCapsReport | null) => void = () => {};
const videoCaps = new Promise<VideoCapsReport | null>((r) => (resolveVideoCaps = r));

/**
 * What the video decoders declared (H.264 level, largest frames, size-rate
 * answers), null off Android. Settles once the probe has asked them; for the
 * video_caps beacon only.
 */
export function getVideoCapsReport(): Promise<VideoCapsReport | null> {
  return videoCaps;
}

// Settles once the launch probe has resolved the audio declaration, or failed
// to: a negotiation waits on it, bounded by AUDIO_PROBE_WAIT_MS.
let resolveAudioDeclared: () => void = () => {};
const audioDeclared = new Promise<void>((r) => (resolveAudioDeclared = r));
export const AUDIO_PROBE_WAIT_MS = 4000;

let resolveCheck: (c: DecoderCheck | null) => void = () => {};
const decoderCheck = new Promise<DecoderCheck | null>((r) => (resolveCheck = r));

/**
 * The launch check of the app's own decoder (benchmark, verdict, a previous
 * run that died decoding), null on a build without it. Settles with the probe.
 */
export function getDecoderCheck(): Promise<DecoderCheck | null> {
  return decoderCheck;
}

/**
 * The player's decoder fell behind: stop declaring it, so the next session
 * gets the server's audio transcode. The native side remembers it too.
 */
export function dropPlayerAudioCodecs(): void {
  if (playerCodecs.length === 0) return;
  playerCodecs = [];
  if (resolvedFrom) current = resolveAudioCodecs(BASELINE, resolvedFrom.outcome, resolvedFrom.sink, []);
  log.warn(`player decoder dropped, declared=${current.join(",")}`);
}

/**
 * The audio codecs this device actually decodes (or passes through over
 * HDMI), for the play-session's supportedAudioCodecs declaration. Synchronous:
 * returns the baseline until the one-shot native probe (kicked at module
 * load) lands. The module can load with the player screen itself, so a
 * negotiation goes through refreshAudioSink, which waits for the probe:
 * otherwise the first session after a cold start declares the baseline and
 * gets an audio transcode for a codec the app decodes.
 */
export function getDeviceAudioCodecs(): string[] {
  if (refused.size === 0) return current;
  return current.filter((c) => !refused.has(canonicalAudioCodec(c)));
}

/**
 * Stops declaring a codec the player could not decode, for the rest of this
 * run. True when the declaration changed - asking the server again is only
 * worth it then: a codec never declared got the same stream for another
 * reason.
 */
export function refuseAudioCodec(codec: string): boolean {
  const c = canonicalAudioCodec(codec);
  if (!c || refused.has(c)) return false;
  const wasDeclared = current.some((d) => canonicalAudioCodec(d) === c);
  refused.add(c);
  log.warn(`player could not decode ${c}, declared=${getDeviceAudioCodecs().join(",")}`);
  return wasDeclared;
}

/**
 * The codecs this app's own player decodes (ac3go), [] until the probe lands
 * or when the build has no such decoder. It also downmixes them itself, from
 * the stream's own mix levels.
 */
export function getPlayerAudioCodecs(): string[] {
  return playerCodecs;
}

// Audio codecs this device accepts as a RAW passthrough inside the server's
// fMP4 segments, on top of the always-wired AAC/AC-3/E-AC-3. A DIFFERENT
// question from getDeviceAudioCodecs(): every platform here decodes MP3, but
// only media3/ExoPlayer reads it back out of an fMP4 `mp4a` sample entry.
// AVPlayer does not take MP3 in that container at all, so iOS and tvOS
// declare nothing and keep the server-side AAC re-encode.
//
// Why it is worth asking for: re-encoding an already-lossy track cascades.
// Measured on a 128 kbps MP3 DVD rip, coding noise under the
// signal at the server's 192k rendition was 30.6 dB on dialogue but only
// 20.3 dB on dense music - which is what "the background is not on the same
// plane as the voices" sounds like. A passthrough adds none of it.
// Opus joins mp3 on Android: media3/ExoPlayer demuxes Opus in fMP4 (the
// Opus-in-ISOBMFF binding); AVPlayer takes neither, so Apple stays empty.
const FMP4_AUDIO_PASSTHROUGH = Platform.OS === "android" ? ["mp3", "opus"] : [];

/**
 * The audio codecs this device takes muxed in fMP4, for the play session's
 * fmp4AudioPassthrough declaration (proto field + `?fmp4AudioPassthrough=` on
 * the HLS master). Static: it depends on the player engine, not on the device.
 */
export function getFmp4AudioPassthrough(): string[] {
  return FMP4_AUDIO_PASSTHROUGH;
}

export type AudioProbeOutcome =
  | { status: "unavailable" }
  | { status: "error" }
  | { status: "ok"; codecs: string[] };

/**
 * Pure resolution of the codec list to declare to the server. The decoder
 * list comes from the legacy module when it answered, else from the sink
 * probe's own MediaCodecList reading; with no evidence at all the baseline
 * goes through untouched (Apple keeps its Dolby, Android has none).
 *
 * For the Dolby/DTS family the SINK decides, not the decoder: a decoder that
 * renders choppy (measured on a tablet) must not be declared, and
 * a passthrough box without any decoder must be - ExoPlayer hands the
 * bitstream to the receiver. See declarableAudioCodecs in @evey/media-caps.
 * playerDecoders (ac3go in the phone's player) are declared in every case.
 */
export function resolveAudioCodecs(
  baseline: string[],
  outcome: AudioProbeOutcome,
  probe: AudioProbe | null,
  playerDecoders: string[] = [],
): string[] {
  const legacy = outcome.status === "ok" && outcome.codecs.length > 0 ? outcome.codecs : null;
  const decoders = legacy ?? (probe && probe.decoders.length > 0 ? probe.decoders : null);
  if (!decoders) {
    const extra = playerDecoders.filter((c) => !baseline.includes(c));
    return extra.length > 0 ? [...baseline, ...extra] : baseline;
  }
  return declarableAudioCodecs(decoders, probe, playerDecoders);
}

let hdrSupported = false;

/**
 * Whether the display rendered HDR10/HLG natively AT STARTUP. False until the
 * native probe lands (and always false without the MediaCaps module) - the
 * safe default, the server then tonemaps to SDR like before. Dolby Vision
 * alone doesn't count: the server treats a bare SupportsHDR as HDR10-capable
 * and DoVi sources always tonemap server-side anyway.
 *
 * A display changes under a running app (HDMI re-plugged, AVR powered on):
 * probeDisplayHdr in ./displayHdr asks again at every negotiation and is what
 * a player should read. This memoised answer stays for the phone, whose
 * panel does not change.
 */
export function getDeviceHdrSupport(): boolean {
  return hdrSupported;
}

let dolbyVisionSupported = false;

/**
 * Whether the display also rendered Dolby Vision at startup, read beside
 * getDeviceHdrSupport and memoised like it (displaySupportsDolbyVision in
 * @evey/media-caps holds the rule). False until the probe lands.
 */
export function getDeviceDolbyVisionSupport(): boolean {
  return dolbyVisionSupported;
}

let maxH264Level: number | undefined;

/**
 * Highest H.264 level_idc the hardware decoder takes (41 = 4.1), for the
 * `?maxH264Level=` cap. Undefined until the probe lands or when the device
 * cannot answer: the server then stays level-blind, exactly as before.
 */
export function getDeviceMaxH264Level(): number | undefined {
  return maxH264Level;
}
let videoLimits: VideoDecoderLimits | undefined;
/**
 * The video decoders' hard limits (largest picture, 10-bit codecs), for the
 * `?maxHeight=`/`?maxWidth=`/`?pixelFormats=` declaration. Undefined until
 * the probe lands or when the device cannot answer: the server then judges
 * by codec name, exactly as before.
 */
export function getDeviceVideoLimits(): VideoDecoderLimits | undefined {
  return videoLimits;
}

async function probe(): Promise<void> {
  if (Platform.OS === "android") {
    try {
      maxH264Level = (await getMaxH264Level()) ?? undefined;
    } catch {
      /* stay level-blind */
    }
    try {
      videoLimits = (await getVideoDecoderLimits()) ?? undefined;
    } catch {
      /* stay limit-blind */
    }
    resolveVideoCaps({ maxH264Level, limits: videoLimits });
  } else {
    resolveVideoCaps(null);
  }
  let outcome: AudioProbeOutcome = { status: "unavailable" };
  if (native) {
    try {
      const codecs = await native.getSupportedAudioCodecs();
      outcome = { status: "ok", codecs: Array.isArray(codecs) ? codecs : [] };
    } catch {
      outcome = { status: "error" };
    }
  }
  // Never throws, null when the Expo module isn't in this build.
  const sink = Platform.OS === "android" ? await getAudioProbe() : null;
  // Declare what the sink takes before the decoder check, the slow part of a
  // cold start: a negotiation that stops waiting before that check ends must
  // still carry the Dolby/DTS family the sink passes. The server completes
  // the player's own codecs from this device's previous check.
  resolvedFrom = { outcome, sink };
  current = resolveAudioCodecs(BASELINE, outcome, sink, []);
  // The launch check benchmarks ac3go first: on a CPU too slow for it, or
  // after a run that died while it decoded, it is not declared. A build
  // without the check declares what the module lists.
  const check = Platform.OS === "android" ? await checkPlaybackDecoder() : null;
  resolveCheck(check);
  const player = check ? check.decoders : Platform.OS === "android" ? await getPlayerAudioDecoders() : [];
  playerCodecs = player;
  resolvedFrom = { outcome, sink };
  current = resolveAudioCodecs(BASELINE, outcome, sink, player);
  resolveAudioDeclared();
  // Single log line so a "silent audio" report can be diagnosed from device
  // logs without guessing what this device actually detected and declared.
  log.info(`audio probe=${outcome.status} sink=${sink ? "ok" : "none"} player=${player.join(",") || "none"}${check?.blockedBy ? ` blocked=${check.blockedBy}` : ""} declared=${current.join(",")}`);

  // The shared Expo probe first, the legacy old-bridge module as a fallback:
  // the rule for what a display list means (HDR10 family yes, Dolby Vision
  // alone no) lives ONCE, in @evey/media-caps.
  try {
    const shared = await getDisplayHdrTypes();
    if (shared) {
      log.info(`display hdr=${shared.join(",") || "none"}`);
      hdrSupported = displaySupportsHdr(shared);
      dolbyVisionSupported = displaySupportsDolbyVision(shared);
      return;
    }
  } catch {
    /* fall through to the legacy module */
  }
  if (!native?.getHdrTypes) return;
  try {
    const types = await native.getHdrTypes();
    hdrSupported = displaySupportsHdr(types);
    dolbyVisionSupported = displaySupportsDolbyVision(types);
  } catch {
    /* stay SDR */
  }
}

void probe().finally(() => resolveAudioDeclared());

/**
 * Asks the audio sink again before a negotiation: the Dolby/DTS family is
 * declared on the sink's say-so, and the sink changes under a running app (an
 * HDMI cable pulled, a receiver switched off). The launch answer would keep
 * declaring a DTS the device can no longer pass through. Settles whatever
 * happens: a failed probe keeps the previous declaration.
 */
export async function refreshAudioSink(): Promise<void> {
  if (Platform.OS !== "android") return;
  let timer: ReturnType<typeof setTimeout> | undefined;
  await Promise.race([
    audioDeclared,
    // A probe that never answers costs this wait once, not on every start.
    new Promise<void>((r) => (timer = setTimeout(() => (resolveAudioDeclared(), r()), AUDIO_PROBE_WAIT_MS))),
  ]);
  clearTimeout(timer);
  if (!resolvedFrom) return;
  try {
    const sink = await getAudioProbe();
    resolvedFrom = { outcome: resolvedFrom.outcome, sink };
    const next = resolveAudioCodecs(BASELINE, resolvedFrom.outcome, sink, playerCodecs);
    if (next.join(",") !== current.join(",")) log.info(`audio sink changed, declared=${next.join(",")}`);
    current = next;
  } catch {
    /* keep the previous declaration */
  }
}
