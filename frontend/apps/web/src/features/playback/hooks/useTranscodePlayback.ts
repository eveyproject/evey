import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Hls from "hls.js";
import { createPlayerEventReporter, notifyProfileClosed, type PlayerAudioStream, type RungSize } from "@evey/api";
import { buildTranscodeHlsUrl, levelInAudioGroup, liftForcedMuteOnNextGesture, pickPinnedLevel, pickTranscodeResumeSec, prefersNativeHLS, startPlayback, forwardBufferSeconds, MAX_FORWARD_BUFFER_SEC } from "./hlsPlayerUtils";
import { playbackSnapshot } from "../playbackSnapshot";
import { splitCodecs, trackRendition } from "@evey/client";
import { dashUrlFor, devDashEnabled, retireDevDash, startDevDash } from "./devDash";
import { isShedCode, playingFromHlsLevel, type PlayingVariant, type ShedReason } from "@evey/client";

// Fatal media errors recovered before the error is shown, and the playback
// that has to pass after a recovery before the budget is whole again.
const MAX_MEDIA_RECOVERIES = 2;
const MEDIA_RECOVERY_PLAYED_SEC = 10;

export type { ShedReason };

interface ShedErrorData {
  response?: { code?: number; text?: string };
  networkDetails?: unknown;
}

// Reads the shed reason off a fatal NETWORK_ERROR hls.js reports for a 503.
//
// hls.js's default XHR loader does NOT forward the response BODY to its
// onError callback on a failed request - it only passes
// `{ code: xhr.status, text: xhr.statusText }` (see XhrLoader.readystatechange
// in hls.js), so `data.response.text` here is the HTTP reason phrase (e.g.
// "Service Unavailable"), not our JSON body. The raw XHR is still reachable
// via `data.networkDetails` though, and manifest/level loads use
// `responseType: "text"`, so `.responseText` remains readable after the
// error - that's where the real body lives. `response.text` is checked first
// in case a custom loader (or a future hls.js version) starts forwarding the
// body directly under that field.
function extractShedReason(data: ShedErrorData): ShedReason {
  // A genuine load-shed carries the explicit X-Evey-Error header (the server's
  // shed contract in writeShed). Unlike the JSON body, that header is readable
  // even for a FRAGMENT error, where hls.js's default loader never forwards the
  // body - so a real file_not_ready shed on a segment is still recognised.
  const xhr = data.networkDetails as { getResponseHeader?: (name: string) => string | null } | undefined;
  const header = xhr?.getResponseHeader?.("X-Evey-Error");
  if (isShedCode(header)) return header;

  const raw = data.response?.text || (data.networkDetails as { responseText?: string } | undefined)?.responseText;
  if (raw) {
    try {
      const parsed = JSON.parse(raw) as { code?: string };
      if (isShedCode(parsed.code)) return parsed.code;
    } catch {
      // Not our JSON shape (e.g. a proxy's plain-text 503 page) - no explicit
      // shed signal.
    }
  }
  // No X-Evey-Error header and no known body code: this 503 carries no shed
  // signal. It is NOT necessarily a shed - a segment handler returns a plain
  // 503 ("not yet ready, retry") while a deep seek's encoder spins up. Return
  // null and let the caller decide (retry a fragment, default-shed a stream
  // start).
  return null;
}

interface UseTranscodePlaybackArgs {
  videoRef: React.RefObject<HTMLVideoElement | null>;
  hlsRef: React.MutableRefObject<InstanceType<typeof Hls> | null>;
  positionRef: React.MutableRefObject<number>;
  transcodeOffsetRef: React.MutableRefObject<number>;
  wasPausedRef: React.MutableRefObject<boolean>;
  streamTokenRef: React.MutableRefObject<string>;
  onStreamTokenRefreshRef: React.MutableRefObject<() => Promise<string>>;
  transcodeMode: boolean;
  mediaId: string;
  /** The play session id (StartStream): sent as CMCD sid, so the server files
   * the segment requests under the session. Empty: hls.js makes one up. */
  sessionId?: string;
  currentTrackIndex: number;
  /** Track picked by the CLIENT-side hls.js switch (hls.audioTrack), which
   * deliberately does not go through currentTrackIndex so the instance is not
   * destroyed. Natural rebuilds (token refresh, subtitles, offset) read it back
   * for the URL and re-select the rendition after MANIFEST_PARSED. */
  audioTrackOverrideRef?: React.MutableRefObject<number | null>;
  /** The file's audio tracks: which rendition carries the wanted track is
   * read off the rendition (playedState.trackRendition). */
  audioStreams?: PlayerAudioStream[];
  /** Height of the wanted rung (0 = Auto -> the top rung). Read INSIDE
   * MANIFEST_PARSED to pin the level before hls.js loads its first fragment. A
   * ref, not a prop: the value must be readable without a re-render, and the
   * sync effect in HLSPlayer still handles changes made during playback. */
  pinnedQualityRef?: React.MutableRefObject<number>;
  /** Per-segment transfer stats and buffer stalls, for the bandwidth follower. Refs: no rebuild. */
  onFragStatsRef?: React.MutableRefObject<((s: { bytes: number; transferMs: number; levelIdx: number; durationSec: number }) => void) | null>;
  onBufferStallRef?: React.MutableRefObject<(() => void) | null>;
  selectedBurnInTrack: number | null;
  startPositionMs: number;
  onEnded?: () => void;
  setIsBuffering: (v: boolean) => void;
  /** true: the player gives up (error screen). code: why, short ("hls:<detail>", "hls:http_404"), for the QoE fatal mark. */
  setFatalError: (v: boolean, code?: string) => void;
  setShedReason: (v: ShedReason) => void;
  /** Applied audio resync (ms; positive = audio later). Baked into the
   * stream URL - a change re-creates the HLS session with a shifted encode. */
  audioOffsetMs?: number;
  /** Gapless multi-episode session ("gapless playback", per-series toggle).
   * Baked into the stream URL (?gapless=1) - the server falls back to the
   * normal per-episode master when it can't honour it. */
  gapless?: boolean;
  /** wasm-audio path: request a VIDEO-ONLY master (?wasmAudio=1) whose AC-3/
   * E-AC-3 audio is decoded client-side (WasmAudioEngine). Toggling it off (the
   * fallback) rebuilds hls.js against the normal muxed/AAC master. */
  wasmAudio?: boolean;
}

export function useTranscodePlayback({
  videoRef,
  hlsRef,
  positionRef,
  transcodeOffsetRef,
  wasPausedRef,
  streamTokenRef,
  onStreamTokenRefreshRef,
  transcodeMode,
  mediaId,
  sessionId = "",
  currentTrackIndex,
  audioTrackOverrideRef,
  audioStreams,
  pinnedQualityRef,
  onFragStatsRef,
  onBufferStallRef,
  selectedBurnInTrack,
  startPositionMs,
  onEnded,
  setIsBuffering,
  audioOffsetMs = 0,
  gapless = false,
  wasmAudio = false,
  setFatalError,
  setShedReason,
}: UseTranscodePlaybackArgs) {
  const [transcodeStartTime, setTranscodeStartTime] = useState(startPositionMs / 1000);
  // Read at hls.js construction only: a new session id alone must not rebuild
  // the instance.
  const sessionIdRef = useRef(sessionId);
  sessionIdRef.current = sessionId;
  // Sticky once set: an explicit handoff to the transcode ladder (see
  // handoffToTranscode). Read at URL-build time so every rebuild after the
  // handoff - token refresh, seek restart - keeps the vd=transcode pin, never
  // slipping back onto the copy master that stalled. Read imperatively (a ref)
  // so flipping it does not itself re-render; handoffGen drives the rebuild.
  const forceTranscodeRef = useRef(false);
  const [handoffGen, setHandoffGen] = useState(0);
  // Read through a ref: the route rebuilds the callback when the title's
  // metadata lands, and an effect keyed on it destroyed and recreated hls.
  const onEndedRef = useRef(onEnded);
  onEndedRef.current = onEnded;
  // Dev DASH (devDash.ts): set once the server offers no DASH for this title
  // or the player failed - the next rebuild plays the HLS master. Per media.
  const dashFailedRef = useRef(false);
  useEffect(() => { dashFailedRef.current = false; }, [mediaId]);
  // Reset the pin when the media changes (the effect re-runs on mediaId): a new
  // title starts on its own natural decision, not the previous one's handoff.
  useEffect(() => { forceTranscodeRef.current = false; }, [mediaId]);
  // handoffToTranscode swaps the source to the transcode ladder at the live
  // playhead. One-shot (the ref guards re-entry): once on the ladder there are
  // lower rungs and normal ABR takes over. The rebuild resumes at
  // positionRef.current (see the effect), so no position is passed here.
  const handoffToTranscode = useCallback(() => {
    if (forceTranscodeRef.current) return;
    forceTranscodeRef.current = true;
    setHandoffGen((g) => g + 1);
  }, []);
  // The playback-error beacon: what THIS player sees (decode errors, recovery
  // loops, element-level MediaError) becomes a server-side log line. One
  // reporter per media so its dedupe/budget spans the whole viewing, not one
  // hls.js instance (audio/quality switches rebuild the instance).
  const reportPlayerEvent = useMemo(() => createPlayerEventReporter(mediaId), [mediaId]);
  const [hlsLevels, setHlsLevels] = useState<number[]>([]);
  // The same rungs with their widths: a rung is labelled from both.
  const [hlsLevelSizes, setHlsLevelSizes] = useState<RungSize[]>([]);
  // The audio renditions the MASTER declares, read straight from hls.js. The
  // menu is normally built from the server's stream list, but a guest in a
  // "watch together" room cannot ask for it - GetStreamInfo needs a JWT they do
  // not have - and so had no way to pick a language at all. The manifest knows,
  // and it is the same manifest the guest is already playing.
  const [manifestAudioTracks, setManifestAudioTracks] = useState<{ name: string; lang: string }[]>([]);
  // Disarm handle for the forced-mute recovery: at most one armed at a time,
  // and removed on unmount so no document listener outlives the player.
  const disarmMuteLiftRef = useRef<(() => void) | null>(null);
  useEffect(() => () => { disarmMuteLiftRef.current?.(); disarmMuteLiftRef.current = null; }, []);
  // Height (px) of the rung hls.js is actually playing right now. Surfaced so the
  // settings panel can show "Auto (1080p)" instead of a redundant bare "Auto".
  const [autoLevelHeight, setAutoLevelHeight] = useState(0);
  const [autoLevelWidth, setAutoLevelWidth] = useState(0);
  // The variant decoded right now and every variant's BANDWIDTH: the stream
  // info panel describes that rung, not the plan negotiated at start.
  const [playingVariant, setPlayingVariant] = useState<PlayingVariant | null>(null);
  // What the player decodes (playedState.ts): the codecs hls.js set its
  // buffers up with, parsed from the inits it received.
  const [bufferCodecs, setBufferCodecs] = useState<{ video?: string; audio?: string }>({});
  const audioStreamsRef = useRef(audioStreams ?? []);
  audioStreamsRef.current = audioStreams ?? [];
  const [ladderBitrates, setLadderBitrates] = useState<number[]>([]);

  useEffect(() => {
    if (!transcodeMode) return;
    const video = videoRef.current;
    if (!video) return;

    if (hlsRef.current) {
      hlsRef.current.destroy();
      hlsRef.current = null;
    }

    // VOD pipeline: the server precomputes the full manifest covering
    // the entire media (0 → totalDuration) and serves segments on
    // demand. There is no "transcode start offset" - the playhead is
    // an absolute position in the source. transcodeOffset must stay
    // at 0 so positionRef = currentTime matches the absolute time;
    // a non-zero offset (legacy sliding-window assumption) silently
    // produced UI/playhead drift on resume (UI showed 9:45 but
    // playback started at segment 0).
    //
    // Positioning comes from the PLAYLIST, not the fragment's internal
    // timestamp: hls.js places each segment at its absolute EXTINF offset in
    // the precalculated VOD manifest and applies a per-segment timestampOffset.
    // Each ffmpeg session resets the fragment's fMP4 tfdt to 0 (a fresh session
    // always does, with or without -copyts - verified against jellyfin-ffmpeg7),
    // and hls.js tolerates that because the EXTINF drives the timeline. So a
    // seek-spawned rafale at segment N lands at N's manifest position regardless
    // of its tfdt.
    transcodeOffsetRef.current = 0;
    // Resume a rebuild at the LIVE playhead, not the transcodeStartTime STATE.
    // transcodeStartTime is refreshed only by the deliberate switches that call
    // setTranscodeStartTime (audio/subtitle/offset/track) - a plain seek moves
    // positionRef + video.currentTime but leaves transcodeStartTime stale at the
    // last anchor (typically the resume point). So a rebuild NOT routed through a
    // switch - the wasm-audio fallback (setWasmAudioDisabled flips wasmAudio, a
    // dep of this effect), a gapless toggle - resumed at the stale anchor and
    // yanked the picture back: "click 12:25, land at 12:05" (the gap = how far
    // the viewer seeked past the last anchor). positionRef.current is the true
    // live position (updated by timeupdate AND written synchronously by
    // handleSeekRequest), initialised to startPositionMs/1000, so it is always
    // the correct resume target; transcodeStartTime stays a dep purely as the
    // rebuild TRIGGER. Fall back to it only if positionRef is somehow 0.
    const initialSeekSec = pickTranscodeResumeSec(positionRef.current, transcodeStartTime);

    const hlsUrl = buildTranscodeHlsUrl(
      mediaId,
      streamTokenRef.current,
      audioTrackOverrideRef?.current ?? currentTrackIndex,
      selectedBurnInTrack,
      // A pre-warm hint for the server (the seek below moves the playhead).
      initialSeekSec,
      audioOffsetMs,
      gapless,
      wasmAudio,
      forceTranscodeRef.current,
    );

    setPlayingVariant(null);
    setLadderBitrates([]);
    if (devDashEnabled() && !dashFailedRef.current) {
      // Dev flag: the same session played as DASH, HLS on any refusal.
      let cancelled = false;
      const fallBack = (reason: string) => {
        if (cancelled || dashFailedRef.current) return;
        reportPlayerEvent({ type: "dev_dash_fallback", details: reason, fatal: false, posSec: positionRef.current });
        dashFailedRef.current = true;
        setHandoffGen((g) => g + 1);
      };
      const started = startDevDash(video, dashUrlFor(hlsUrl), initialSeekSec, {
        onQuality: (l) => { setAutoLevelHeight(l.height); setAutoLevelWidth(l.width ?? 0); setPlayingVariant(playingFromHlsLevel(l)); },
        onError: fallBack,
      }, () => cancelled);
      started.then((s) => {
        if (cancelled) return; // retired below, in the chain
        hlsRef.current = s.shim;
        setHlsLevels(s.levels.map((l) => l.height));
        setHlsLevelSizes(s.levels.map((l) => ({ width: l.width ?? 0, height: l.height })));
        setLadderBitrates(s.levels.map((l) => l.bitrate));
        setManifestAudioTracks(s.audioTracks);
        const override = audioTrackOverrideRef?.current;
        if (override != null && override >= 0 && override < s.audioTracks.length) s.shim.audioTrack = override;
        const pinned = pickPinnedLevel({ levelHeights: s.levels.map((l) => l.height), desiredHeight: pinnedQualityRef?.current ?? 0 });
        if (pinned >= 0) s.shim.currentLevel = pinned;
        if (!wasPausedRef.current) void startPlayback(video, wasmAudio);
      }, (err: unknown) => { if (!cancelled) fallBack(String(err)); });
      const onTime = () => { positionRef.current = video.currentTime; };
      const onEnd = () => { onEndedRef.current?.(); };
      const onWaiting = () => { if (!video.paused) setIsBuffering(true); };
      const onPlaying = () => { setIsBuffering(false); };
      video.addEventListener("timeupdate", onTime);
      video.addEventListener("ended", onEnd);
      video.addEventListener("waiting", onWaiting);
      video.addEventListener("playing", onPlaying);
      video.addEventListener("pause", onPlaying);
      return () => {
        cancelled = true;
        wasPausedRef.current = video.paused;
        video.removeEventListener("timeupdate", onTime);
        video.removeEventListener("ended", onEnd);
        video.removeEventListener("waiting", onWaiting);
        video.removeEventListener("playing", onPlaying);
        video.removeEventListener("pause", onPlaying);
        retireDevDash(started);
        hlsRef.current = null;
        setIsBuffering(false);
      };
    }
    if (prefersNativeHLS()) {
      video.src = hlsUrl;
      // Native-HLS path (Safari macOS laptops + iOS). Preferred wherever the
      // <video> decodes HLS itself - lighter on CPU/battery than hls.js+MSE -
      // not only where MSE is missing. Segment auth rides the httpOnly evey_hls
      // cookie (issued off this master request's ?token=), and the token is the
      // long-lived native session token so a pause can't expire it mid-stream. The
      // stream is transcoded starting at `offset`, so video.currentTime is
      // local to the restarted segment - positionRef must hold the ABSOLUTE
      // position (offset + local) like the Hls.js path does, otherwise every
      // seek after an out-of-buffer restart on Safari lands offset seconds off.
      //
      // currentTime only sticks once metadata is loaded on native HLS, so the
      // resume/restart target is applied in loadedmetadata (mirroring the
      // hls.js MANIFEST_PARSED path). Without this the branch hard-seeked to 0,
      // so every resume from watch progress and every audio/subtitle restart on
      // Safari jumped back to the start of the media.
      function onLoadedMetadata() {
        if (initialSeekSec > 0) video!.currentTime = initialSeekSec;
        if (!wasPausedRef.current) {
          void startPlayback(video!, wasmAudio);
        }
      }
      function onTimeUpdate() { positionRef.current = transcodeOffsetRef.current + video!.currentTime; }
      // The element switches variants on its own and only says so by its size.
      function onResize() {
        if (video!.videoHeight > 0) setPlayingVariant({ width: video!.videoWidth, height: video!.videoHeight });
      }
      function handleEnded() { onEndedRef.current?.(); }
      // Native HLS has no hls.js to observe: the element-level MediaError is
      // the ONLY error signal this path will ever get. Same beacon.
      function onNativeError() {
        const err = video!.error;
        if (!err) return;
        reportPlayerEvent({
          type: "video_element_error",
          details: err.message || "",
          fatal: true,
          code: err.code,
          posSec: transcodeOffsetRef.current + (video!.currentTime || 0),
        });
      }
      video.addEventListener("loadedmetadata", onLoadedMetadata);
      video.addEventListener("timeupdate", onTimeUpdate);
      video.addEventListener("resize", onResize);
      video.addEventListener("ended", handleEnded);
      video.addEventListener("error", onNativeError);
      return () => {
        wasPausedRef.current = video.paused;
        video.removeEventListener("loadedmetadata", onLoadedMetadata);
        video.removeEventListener("timeupdate", onTimeUpdate);
        video.removeEventListener("resize", onResize);
        video.removeEventListener("ended", handleEnded);
        video.removeEventListener("error", onNativeError);
        video.src = "";
      };
    }

    // Where MANIFEST_PARSED puts the playhead. A token refresh reloads the
    // manifest on this same instance: it must land on the live position, not on
    // the mount-time resume point (prod 2026-10-12, resume after a long pause
    // jumped back to the end of the film).
    let resumeSec = initialSeekSec;

    const hls = new Hls({
      // Load from the resume position: with -1 hls.js fetched fragment 0 first,
      // which opened a GPU encoder at 0 nobody read (prod 2026-09-09).
      startPosition: initialSeekSec > 0 ? initialSeekSec : -1,
      // No bandwidth-test fragment on level 0: on this server every rung
      // playlist opens a GPU decode of the source (prod 2026-09-11, a 480p
      // rafale nobody read next to the 2160p one).
      testBandwidth: false,
      maxBufferLength: 30,
      maxMaxBufferLength: 60,
      // ABR only sees bandwidth: a 2160p rung the browser decodes at 2 fps
      // stayed selected (72 % dropped frames, prod 2026-09-09). Cap it on drops.
      capLevelOnFPSDrop: true,
      fpsDroppedMonitoringPeriod: 5000,
      fpsDroppedMonitoringThreshold: 0.2,
      // Long-distance seeks spawn a fresh rafale on the server side;
      // ffmpeg can take 10-15 s to produce segment 0 of that rafale
      // on a 4K HEVC source. The hls.js default fragLoadingTimeOut
      // (20 s) is right at the edge and can fire when the rafale
      // races startup → "fragLoadTimeOut" surfaced as a fatal error
      // on legitimate seeks. Bump the per-fragment timeout to 60 s;
      // the orchestrator's own segmentWaitTimeout (25 s) keeps a
      // genuinely stuck request from hanging indefinitely.
      fragLoadingTimeOut: 60_000,
      fragLoadingMaxRetry: 4,
      // A fragment error hls.js does not retry (every 4xx, so the 401 of a
      // stream token that lapsed during a pause) otherwise clears the pinned
      // rung and hands playback to the free ABR this player keeps off. The
      // handler below refreshes the token and reloads on the same rung.
      preserveManualLevelOnError: true,
      // Emit CMCD (CTA-5004) on every segment / playlist request. The
      // server reads br, bl, mtp, bs, su, sid, ... and stores them in
      // playback_qoe_events for the /admin/qoe dashboard, plus uses
      // bs=1 to wake up a throttled ffmpeg immediately. Query mode
      // (?CMCD=...); sid is the play session id, so every rebuild of this
      // instance files under the same session (the native apps do the same).
      cmcd: sessionIdRef.current ? { sessionId: sessionIdRef.current } : {},
      xhrSetup: (xhr: XMLHttpRequest, url: string) => {
        const tok = streamTokenRef.current;
        if (!tok) return;
        // The server bakes the stream token into segment URIs in the master/sub
        // playlists. The token has a 5-min sliding TTL that lapses during pause,
        // so on resume those baked-in URLs return 401. After a 401 retry refreshes
        // the token, every subsequent xhr must override the URL token - so we
        // always strip and re-inject, regardless of what the URL carries.
        try {
          const u = new URL(url, window.location.origin);
          u.searchParams.set("token", tok);
          xhr.open("GET", u.toString(), true);
        } catch {
          if (!url.includes("token=")) {
            const sep = url.includes("?") ? "&" : "?";
            xhr.open("GET", `${url}${sep}token=${tok}`, true);
          }
        }
      },
    });
    hlsRef.current = hls;
    setBufferCodecs({});

    hls.loadSource(hlsUrl);
    hls.attachMedia(video);
    hls.on(Hls.Events.BUFFER_CODECS, (_evt, data) => {
      const av = splitCodecs(data.audiovideo?.codec);
      setBufferCodecs((prev) => ({
        video: data.video?.codec ?? av.video ?? prev.video,
        audio: data.audio?.codec ?? av.audio ?? prev.audio,
      }));
    });

    // The forward buffer follows the rung's bitrate: hls.js reads these on
    // every buffer check, so a 70 Mb/s rung stays under the MSE byte quota.
    const fitBufferToLevel = (idx: number) => {
      const bps = hls.levels?.[idx]?.bitrate ?? 0;
      const secs = forwardBufferSeconds(bps);
      hls.config.maxBufferLength = secs;
      hls.config.maxMaxBufferLength = Math.min(2 * MAX_FORWARD_BUFFER_SEC, secs * 2);
    };
    // Track the rung ABR actually settled on, so "Auto" can show its resolution.
    hls.on(Hls.Events.LEVEL_SWITCHED, (_evt, data) => {
      fitBufferToLevel(data.level);
      const lvl = hls.levels?.[data.level];
      if (lvl?.height) {
        setAutoLevelHeight(lvl.height);
        setAutoLevelWidth(lvl.width ?? 0);
      }
      setPlayingVariant(playingFromHlsLevel(hls.levels?.[data.level]));
    });

    hls.on(Hls.Events.MANIFEST_PARSED, () => {
      // Pin the rung HERE, before any fragment load. The sync effect in
      // HLSPlayer is not enough: it depends on state set by setHlsLevels just
      // below, so it lands one re-render too late, and in that window hls.js
      // starts on free ABR at level 0 - a SECOND ffmpeg on the same hash, on a
      // host that only sustains one encode (see pickPinnedLevel).
      // The wanted audio track's rendition, found by the track it carries.
      // A master that groups renditions by codec has one variant per group at
      // each height: the pin takes the one that plays the wanted group, not
      // whichever came last (which played the last group's audio whatever the
      // track asked for - measured on the demo).
      const wantedRendition = trackRendition(hls.allAudioTracks, audioTrackOverrideRef?.current ?? currentTrackIndex, audioStreamsRef.current);
      const pinned = levelInAudioGroup(hls.levels, pickPinnedLevel({
        levelHeights: hls.levels.map((l) => l.height),
        desiredHeight: pinnedQualityRef?.current ?? 0,
      }), wantedRendition?.groupId);
      // startLevel too: startLoad reads it to pick the FIRST playlist, and
      // currentLevel alone still sent it to level 0.
      if (pinned >= 0) hls.startLevel = pinned;
      if (pinned >= 0 && hls.currentLevel !== pinned) {
        hls.currentLevel = pinned;
      }
      if (pinned >= 0) fitBufferToLevel(pinned);
      if (wantedRendition) hls.setAudioOption(wantedRendition);
      setHlsLevels(hls.levels.map((l) => l.height));
      setHlsLevelSizes(hls.levels.map((l) => ({ width: l.width ?? 0, height: l.height })));
      setLadderBitrates(hls.levels.map((l) => l.bitrate));
      // A master with no audio group has no audioTracks at all, and neither
      // does a stripped-down player in a test: absent is a legitimate answer.
      setManifestAudioTracks(
        (hls.audioTracks ?? []).map((t) => ({ name: t.name ?? t.lang ?? "", lang: t.lang ?? "" })),
      );
      // Re-select the track chosen by the client-side switch: this rebuild
      // (token refresh, subtitles, offset) did not go through
      // currentTrackIndex, and the master's DEFAULT is not enough to re-aim the
      // rendition when the URL carried the previous track.
      // (The rendition itself is selected above, by the track it carries.)
      // NB: hls.js ABR is intentionally NOT used on this transcode path - the
      // level-sync effect in HLSPlayer PINS a single rung (top for Auto, the chosen
      // one for manual) because free ABR loads several rungs at once on a transcode
      // box and thrashes. So no startLevel / abrEwmaDefaultEstimate tuning here.
      // VOD pipeline: the manifest covers the full media duration so we
      // seek the resume target via video.currentTime, which causes
      // hls.js to request the matching segment from the server.
      // SegmentOrchestrator (or the copy rung) spawns a rafale at that segment
      // with the matching -ss; hls.js accepts it because the playlist's EXTINF
      // places the segment - the fragment's tfdt resets to 0 per session and is
      // tolerated (positioning is by the manifest, not the fragment timestamp).
      if (resumeSec > 0) {
        video.currentTime = resumeSec;
      } else if (video.currentTime !== 0) {
        video.currentTime = 0;
      }
      // The video ELEMENT survives the rebuild, so its mute state here is the
      // viewer's intent from just before the switch, not a default.
      const wantedSound = !video.muted;
      // A rebuild while PAUSED must not resume playback - the native-HLS branch
      // already honoured wasPausedRef, this one did not, so switching track
      // while paused started the film again on its own.
      if (wasPausedRef.current) return;
      // Sound or nothing: a browser that blocks the autoplay leaves the video
      // paused and unmuted, and the controls' play button starts it on one click.
      void startPlayback(video, wasmAudio).then(() => {
        // The browser forced a muted start while the viewer was listening.
        // Without this recovery the mute sticks for the rest of the viewing
        // (the element is never recreated); the next gesture lifts it.
        if (wantedSound && video.muted) {
          disarmMuteLiftRef.current?.();
          disarmMuteLiftRef.current = liftForcedMuteOnNextGesture(video);
        }
      });
    });

    let retries = 0;
    let consecutive404 = 0;
    // Fatal media errors are recovered twice (the second time with the audio
    // codec swapped, as hls.js advises), then shown. The budget is not given
    // back by a loaded fragment, since a recovery loads one itself, but by
    // playback moving on: a decode error later in the film is a new incident.
    let mediaRecoveries = 0;
    let mediaRecoveryAt = 0;
    hls.on(Hls.Events.ERROR, (_, data) => {
      if (data.details === "bufferStalledError") onBufferStallRef?.current?.();
      // Beacon every MEDIA error (fatal or not - the non-fatal ones are the
      // first symptom of a garbled stream) and every fatal error of any type.
      // The 2026-07-15 rainbow incident left zero server-side trace; this line
      // is what makes the next one diagnosable from the admin logs.
      if (data.fatal || data.type === Hls.ErrorTypes.MEDIA_ERROR) {
        const sn = data.frag?.sn;
        // A 401 is the stream token expiring behind a long pause: the branch
        // below refreshes it and playback resumes (prod, every case since
        // 2026-09-08). Reported as fatal it read as a dead playback in the
        // server's telemetry; it is a recovery, and named as one.
        const tokenExpired = data.type === Hls.ErrorTypes.NETWORK_ERROR && data.response?.code === 401;
        reportPlayerEvent({
          type: tokenExpired ? "hls_token_refresh" : data.fatal ? "hls_fatal" : "hls_media_error",
          details: data.details,
          fatal: data.fatal && !tokenExpired,
          code: data.response?.code ?? 0,
          variant: data.frag?.level ?? 0,
          segment: typeof sn === "number" ? sn : 0,
          posSec: transcodeOffsetRef.current + (video.currentTime || 0),
          state: playbackSnapshot(video),
        });
      }
      // A kids profile reaching the end of its opening hours: the server
      // refuses the next segment, and the lock screen takes over at once
      // instead of after the next progress tick.
      if (data.response?.code === 403 && (data.networkDetails as { getResponseHeader?: (n: string) => string | null } | undefined)?.getResponseHeader?.("X-Evey-Error") === "profile_closed") {
        notifyProfileClosed({});
        return;
      }
      if (!data.fatal) return;
      if (import.meta.env.DEV) console.warn("[player] HLS fatal error:", data.type, data.details, data.response?.code);
      if (data.type === Hls.ErrorTypes.NETWORK_ERROR && data.response?.code === 503) {
        const shed = extractShedReason(data);
        const isFragment = data.details === "fragLoadError" || data.details === "fragLoadTimeOut";
        if (shed) {
          // Explicit server load-shed (X-Evey-Error / body code): surface a
          // typed, non-technical reason and offer a manual retry, without
          // burning the generic retry budget below.
          setShedReason(shed);
          return;
        }
        if (!isFragment) {
          // A 503 on STREAM START (manifest/level) with no explicit code: keep
          // the "too many streams" default framing - its "try again shortly"
          // copy reads fine either way, and the box is genuinely refusing.
          setShedReason("too_many_streams");
          return;
        }
        // A 503 on a FRAGMENT with no shed signal is the segment handler's
        // transient "not yet ready, retry" - e.g. a deep seek whose audio
        // rebase encoder is still spinning up. Fall through to the generic
        // retry/backoff below instead of killing playback with a shed overlay.
      }
      retries++;
      if (retries > 20) {
        setFatalError(true, `hls:${data.details}`);
        return;
      }
      if (data.type === Hls.ErrorTypes.NETWORK_ERROR) {
        if (data.response?.code === 401) {
          void (async () => {
            try {
              const newToken = await onStreamTokenRefreshRef.current();
              streamTokenRef.current = newToken;
              // The token refresh is async; if the effect re-ran meanwhile
              // (audio/subtitle/quality switch destroyed this instance and
              // built a new one), don't drive the dead instance - the live
              // one in hlsRef is already loading.
              if (hls !== hlsRef.current) return;
              // For manifest/level failures, hls.js holds a stale URL with the
              // expired token. xhrSetup rewrites the token on every request,
              // but loadSource is needed to retry the manifest itself; for
              // fragment failures startLoad re-drives the loader.
              const isManifestLevel =
                data.details === "manifestLoadError" ||
                data.details === "manifestLoadTimeOut" ||
                data.details === "manifestParsingError" ||
                data.details === "levelLoadError" ||
                data.details === "levelLoadTimeOut";
              if (isManifestLevel) {
                const seekPos = transcodeOffsetRef.current + (video.currentTime || 0);
                resumeSec = video.currentTime || 0;
                const freshUrl = buildTranscodeHlsUrl(mediaId, newToken, audioTrackOverrideRef?.current ?? currentTrackIndex, selectedBurnInTrack, seekPos, audioOffsetMs, gapless, wasmAudio, forceTranscodeRef.current);
                hls.loadSource(freshUrl);
                hls.startLoad(resumeSec > 0 ? resumeSec : -1);
              } else {
                // Without a position the subtitle controller restarts at -1 and
                // refetched the film's first cues (prod 2026-10-12).
                const pos = video.currentTime || 0;
                hls.startLoad(pos > 0 ? pos : -1);
              }
            } catch {
              // Only fail the LIVE instance - if the effect re-ran during the
              // async refresh (audio/subtitle/quality switch), this hls is dead
              // and the new one in hlsRef is already loading.
              if (hls === hlsRef.current) setFatalError(true, "hls:token_refresh_failed");
            }
          })();
          return;
        }
        // 404: the session's segments are gone (cache eviction, restart).
        // 410: the server refused a STALE rendition URL - the ladder reshaped
        // under this player (capability flap, admission change) and our URLs
        // no longer name the renditions we think they do. Serving them anyway
        // is how the 2026-07-15 rainbow screen happened; the cure is the same
        // as the 404's: rebuild the player at the current position, which
        // refetches a coherent master with fresh sealed URLs.
        if (data.response?.code === 404 || data.response?.code === 410) {
          consecutive404++;
          if (consecutive404 >= 2) {
            // Give up first: the QoE fatal mark reads the playhead off the
            // element, which the teardown below resets to 0.
            setFatalError(true, `hls:http_${data.response?.code}`);
            hls.destroy();
            // The other two teardowns in this file null the ref alongside
            // destroy(); this one did not, leaving a destroyed instance
            // reachable through hlsRef. HLSPlayer reads hlsRef.current and then
            // hls.levels / hls.currentLevel, so the only thing hiding it today
            // is the fatal-error overlay sitting in front of those controls.
            hlsRef.current = null;
            video.removeAttribute("src");
            video.load();
            return;
          }
          const seekPos = transcodeOffsetRef.current + (video.currentTime || 0);
          if (seekPos > 0) {
            setTranscodeStartTime(seekPos);
          } else {
            // At position 0 the state setter is a no-op (same value, no
            // re-render): refetch the master in place instead, 401-style. The
            // fresh master carries freshly sealed URLs.
            const freshUrl = buildTranscodeHlsUrl(mediaId, streamTokenRef.current, audioTrackOverrideRef?.current ?? currentTrackIndex, selectedBurnInTrack, 0, audioOffsetMs, gapless, wasmAudio, forceTranscodeRef.current);
            hls.loadSource(freshUrl);
            hls.startLoad();
          }
          return;
        }
        const delay = Math.min(2000 * Math.pow(1.5, retries - 1), 15000);
        setTimeout(() => { if (hls === hlsRef.current) hls.startLoad(); }, delay);
      } else if (data.type === Hls.ErrorTypes.MEDIA_ERROR) {
        // No recovery changes a decoder that cannot play the codec it got.
        if (data.details === "manifestIncompatibleCodecsError" || mediaRecoveries >= MAX_MEDIA_RECOVERIES) {
          setFatalError(true, `hls:${data.details}`);
          return;
        }
        mediaRecoveries++;
        mediaRecoveryAt = transcodeOffsetRef.current + (video.currentTime || 0);
        if (mediaRecoveries > 1) hls.swapAudioCodec();
        hls.recoverMediaError();
      } else {
        setFatalError(true, `hls:${data.details}`);
      }
    });
    hls.on(Hls.Events.FRAG_LOADED, (_, data) => {
      retries = 0; consecutive404 = 0; setShedReason(null);
      const frag = data?.frag;
      if (frag?.type === "main" && frag.stats) {
        const st = frag.stats;
        onFragStatsRef?.current?.({ bytes: st.total, transferMs: st.loading.end - st.loading.first, levelIdx: frag.level, durationSec: frag.duration });
      }
    });

    function onTimeUpdate() {
      positionRef.current = transcodeOffsetRef.current + video!.currentTime;
      if (mediaRecoveries > 0 && positionRef.current - mediaRecoveryAt >= MEDIA_RECOVERY_PLAYED_SEC) mediaRecoveries = 0;
    }
    function handleEnded() { onEndedRef.current?.(); }
    // A PAUSED player is not buffering. The browser fires `waiting` on pause too
    // (and on a seek while paused), and no `playing` follows to clear it - so the
    // "Buffering…" overlay sat in the middle of the screen for as long as you were
    // paused. Only ever spin for a stall during PLAYBACK.
    function handleWaiting() { if (!video!.paused) setIsBuffering(true); }
    function handlePlaying() { setIsBuffering(false); }
    function handlePause() { setIsBuffering(false); }
    // The element-level MediaError is the decoder's own verdict (code 3 =
    // MEDIA_ERR_DECODE - the "rainbow screen" family): report it even when
    // hls.js swallows or recovers the underlying event.
    function handleVideoError() {
      const err = video!.error;
      if (!err) return;
      reportPlayerEvent({
        type: "video_element_error",
        details: err.message || "",
        fatal: true,
        code: err.code,
        posSec: transcodeOffsetRef.current + (video!.currentTime || 0),
      });
    }
    video.addEventListener("timeupdate", onTimeUpdate);
    video.addEventListener("ended", handleEnded);
    video.addEventListener("waiting", handleWaiting);
    video.addEventListener("playing", handlePlaying);
    video.addEventListener("pause", handlePause);
    video.addEventListener("error", handleVideoError);

    return () => {
      wasPausedRef.current = video.paused;
      video.removeEventListener("timeupdate", onTimeUpdate);
      video.removeEventListener("ended", handleEnded);
      video.removeEventListener("waiting", handleWaiting);
      video.removeEventListener("playing", handlePlaying);
      video.removeEventListener("pause", handlePause);
      video.removeEventListener("error", handleVideoError);
      hls.destroy();
      hlsRef.current = null;
      // Clear any in-flight buffering spinner when the instance is torn down
      // (audio/subtitle/quality switch rebuilds it); the fresh instance's
      // waiting/playing events re-drive the state. Avoids a stale spinner
      // surviving the transition.
      setIsBuffering(false);
    };
  // eslint-disable-next-line react-hooks/exhaustive-deps -- streamTokenRef/onStreamTokenRefreshRef/onEndedRef read imperatively; setFatalError/setShedReason/setIsBuffering/setTranscodeStartTime are stable setState
  }, [transcodeMode, mediaId, currentTrackIndex, transcodeStartTime, selectedBurnInTrack, audioOffsetMs, gapless, wasmAudio, handoffGen]);

  return { transcodeStartTime, setTranscodeStartTime, hlsLevels, hlsLevelSizes, autoLevelHeight, autoLevelWidth, playingVariant, ladderBitrates, manifestAudioTracks, handoffToTranscode, bufferCodecs };
}
