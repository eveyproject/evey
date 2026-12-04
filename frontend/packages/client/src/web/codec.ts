// canPlayHevc reports whether this browser can actually decode HEVC on the
// streaming (MSE) path. Lazily memoized ON PURPOSE, not computed at module load:
// the MediaSource.isTypeSupported probe below makes Firefox log "no decoder for
// video/mp4; codecs=hvc1/hev1" to the console every time it runs on a machine
// whose OS advertises HEVC on the plain <video> element while its MSE cannot
// decode it. This module is pulled into the initial bundle (via the eagerly
// imported /watch route → HLSPlayer), so an eager IIFE fired that log on EVERY
// page at startup - home included - with no video present. Deferring the probe
// to the first call (only reached when a playback session starts, via
// getBrowserCapabilities) keeps it and its console log off non-playback views.
let hevcSupport: boolean | undefined;
// The bare forms first (Firefox answers them), then full RFC 6381 strings,
// Main and Main 10 at level 5.1: Chromium engines, televisions included,
// reject a bare "hvc1" as ambiguous and only answer a qualified one.
export const HEVC_PROBE_TYPES = [
  'video/mp4; codecs="hvc1"',
  'video/mp4; codecs="hev1"',
  'video/mp4; codecs="hvc1.1.6.L153.B0"',
  'video/mp4; codecs="hvc1.2.4.L153.B0"',
];
export function canPlayHevc(): boolean {
  if (hevcSupport !== undefined) return hevcSupport;
  const v = document.createElement("video");
  // "maybe" is unreliable (Firefox returns it without actual HEVC support), so
  // require "probably" on the plain element first.
  const byElement = HEVC_PROBE_TYPES.some((type) => v.canPlayType(type) === "probably");
  if (!byElement) return (hevcSupport = false);
  // The streaming path is hls.js → Media Source Extensions. Firefox on Windows
  // reports HEVC "probably" on the plain <video> element (via the OS decoder)
  // while its MSE cannot decode HEVC - advertising hevc then makes the server
  // direct-play a stream MSE chokes on ("no decoder for video/mp4; codecs=hvc1").
  // Gate on isTypeSupported so we only claim HEVC the actual (MSE) path can do.
  // No MSE at all (native/progressive path) → keep the element result.
  const MS =
    typeof window !== "undefined"
      ? (window.MediaSource ??
        (window as unknown as { ManagedMediaSource?: typeof MediaSource }).ManagedMediaSource)
      : undefined;
  if (!MS || typeof MS.isTypeSupported !== "function") return (hevcSupport = true);
  return (hevcSupport = HEVC_PROBE_TYPES.some((type) => MS.isTypeSupported(type)));
}

// canDisplayHdr is true only when the display reports an HDR-capable dynamic
// range. Conservative on purpose: a false negative just transcodes/tonemaps
// (a perf cost), while a false positive would direct-play raw HDR to an SDR
// panel and render it washed-out. Dolby Vision is still transcoded server-side
// regardless (this bool can't tell DoVi-capable from HDR10-only).
// A television composes its interface in SDR over an HDR video plane, so its
// browser may only say so through video-dynamic-range.
export const HDR_MEDIA_QUERIES = ["(dynamic-range: high)", "(video-dynamic-range: high)"];
export const canDisplayHdr = (() => {
  try {
    return typeof window !== "undefined"
      && typeof window.matchMedia === "function"
      && HDR_MEDIA_QUERIES.some((q) => window.matchMedia(q).matches);
  } catch {
    return false;
  }
})();

// describeBrowserCaps lists the raw answers behind the declaration, for a
// diagnostic beacon: a television browser has no console anyone reads.
export function describeBrowserCaps(): string {
  const parts: string[] = [];
  try {
    const v = document.createElement("video");
    const MS =
      typeof window !== "undefined"
        ? (window.MediaSource ??
          (window as unknown as { ManagedMediaSource?: typeof MediaSource }).ManagedMediaSource)
        : undefined;
    for (const type of HEVC_PROBE_TYPES) {
      const codec = /codecs="([^"]+)"/.exec(type)?.[1] ?? type;
      const mse = MS && typeof MS.isTypeSupported === "function" ? (MS.isTypeSupported(type) ? "y" : "n") : "-";
      parts.push(`${codec}=${v.canPlayType(type) || "no"}/${mse}`);
    }
    for (const q of HDR_MEDIA_QUERIES) {
      parts.push(`${q}=${typeof window.matchMedia === "function" && window.matchMedia(q).matches ? "y" : "n"}`);
    }
    const s = typeof screen !== "undefined" ? screen : undefined;
    if (s) parts.push(`screen=${s.width}x${s.height}@${typeof devicePixelRatio === "number" ? devicePixelRatio : 1}`);
  } catch (e) {
    parts.push(`error=${e instanceof Error ? e.message : String(e)}`);
  }
  return parts.join(" ");
}

// canWasmDecodeAC3 reports whether this browser should decode AC-3/E-AC-3 in
// WebAssembly (the ac3go decoder) rather than natively. True only when the
// browser CANNOT play those codecs itself AND can run WebAssembly: Chrome,
// Firefox and Edge (which gate Dolby decoding off by default) get the wasm path;
// Safari, which decodes AC-3 natively, keeps the native path. Deliberately kept
// OUT of getBrowserCapabilities().audioCodecs - advertising ac3/eac3 there would
// make the server COPY the audio into the MUXED stream, which MSE then rejects.
// The wasm path is signalled by a separate `?wasmAudio=1` flag instead, so the
// server serves it as an out-of-band rendition the wasm engine decodes.
let _wasmAC3: boolean | undefined;
export function canWasmDecodeAC3(): boolean {
  if (_wasmAC3 !== undefined) return _wasmAC3;
  if (typeof window === "undefined" || typeof WebAssembly === "undefined") {
    return (_wasmAC3 = false);
  }
  const v = document.createElement("video");
  // "" means "cannot play" - both the plain element and MSE must lack it, or we
  // keep the cheaper native path.
  const nativeAC3 =
    v.canPlayType('audio/mp4; codecs="ac-3"') !== "" ||
    v.canPlayType('video/mp4; codecs="ac-3"') !== "" ||
    v.canPlayType('audio/mp4; codecs="ec-3"') !== "" ||
    v.canPlayType('video/mp4; codecs="ec-3"') !== "";
  return (_wasmAC3 = !nativeAC3);
}

// isWasmDecodableAudioCodec reports whether a source audio codec is one the
// ac3go wasm decoder handles (AC-3 / E-AC-3, in every spelling the prober and
// RFC/MIME forms use).
export function isWasmDecodableAudioCodec(codec: string | undefined): boolean {
  switch ((codec ?? "").toLowerCase()) {
    case "ac3":
    case "ac-3":
    case "eac3":
    case "e-ac-3":
    case "ec-3":
      return true;
    default:
      return false;
  }
}

export interface BrowserCapabilities {
  videoCodecs: string[];
  audioCodecs: string[];
  containers: string[];
  hdr: boolean;
}

export function getBrowserCapabilities(): BrowserCapabilities {
  const v = document.createElement("video");
  const canPlay = (type: string) => v.canPlayType(type) !== "";

  const videoCodecs: string[] = [];
  if (canPlay('video/mp4; codecs="avc1.42E01E"')) videoCodecs.push("h264");
  if (canPlayHevc()) videoCodecs.push("hevc");
  // VP8 is deliberately NOT declared although every browser decodes it: it
  // has no hardware decoder, and a 1080p VP8 file played raw stuttered on a
  // loaded desktop where the H.264 transcode it replaced did
  // not. VP9/Opus stay: they are hardware-decoded where they are declared.
  if (canPlay('video/webm; codecs="vp9"')) videoCodecs.push("vp9");
  if (canPlay('video/mp4; codecs="av01.0.00M.08"')) videoCodecs.push("av1");

  const audioCodecs: string[] = ["aac", "mp3", "opus"];
  if (canPlay('audio/mp4; codecs="ac-3"') || canPlay('video/mp4; codecs="ac-3"')) audioCodecs.push("ac3");
  if (canPlay('audio/mp4; codecs="ec-3"') || canPlay('video/mp4; codecs="ec-3"')) audioCodecs.push("eac3");
  if (canPlay("audio/flac")) audioCodecs.push("flac");

  const containers: string[] = [];
  if (canPlay("video/mp4")) containers.push("mp4");
  if (canPlay("video/webm")) containers.push("webm");
  if (canPlay("video/ogg")) containers.push("ogg");

  return { videoCodecs, audioCodecs, containers, hdr: canDisplayHdr };
}
