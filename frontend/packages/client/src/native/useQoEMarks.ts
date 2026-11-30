import { useEffect, useMemo, useRef } from "react";
import { createQoEMarkSender, createQoEMarkTracker, qoeFatalCode, type QoEMarkTracker } from "../lib/qoeMarks";

// The apps' startup, stall and fatal marks, the same as the web player's (see
// lib/qoeMarks), read off expo-video's events instead of a video element's:
//
// - a source starts loading: the first "loading" status, a sourceChange, or a
//   player already loading when the screen attaches;
// - the first playingChange(true) is the first frame (the startup);
// - "loading" once playback has started is a wait for data. It is a stall
//   unless the viewer paused, or the playhead jumped (expo-video has no seek
//   event: a seek shows as a playhead away from where playback would be). A
//   wait that follows a seek the screen made itself (noteSeek, the resume
//   nudge) is a stall only when it lasts (NUDGE_STALL_MS);
// - the next playingChange(true) ends it; a playingChange(false) outside a
//   wait is a pause, which ends nothing but itself;
// - the screen's error state (the player gave up) files the fatal mark.

// Structural: an expo-video VideoPlayer, without importing expo-video here.
export interface QoEMarksPlayer {
  // any: expo types it per event name, which no structural signature matches.
  addListener(event: any, listener: any): { remove(): void };
  readonly currentTime?: number;
  readonly playing?: boolean;
  readonly status?: string;
}

// A playhead this far from where playback would be is a seek, not a stall.
// timeUpdate comes every 0.5 s on the player screens.
export const SEEK_JUMP_SEC = 1.5;
// A seek the screen announces explains the wait that follows within this.
export const NOTED_SEEK_WINDOW_MS = 2000;
// ExoPlayer reports the wait before it says playback stopped; the other way
// round, a stop this close before a wait is the wait, not a pause.
export const STOP_BEFORE_WAIT_MS = 250;

/** The fatal code of a native player error message: its ERROR_CODE_* name, else "native_error". */
export function nativeFatalCode(message: string | null | undefined): string {
  const m = /\bERROR_CODE_[A-Z0-9_]+/.exec(message ?? "");
  return m ? qoeFatalCode(m[0]) : "native_error";
}

export interface NativeQoEMarksWatch {
  stop(): void;
  /** The screen seeks on its own (a nudge in place): the next wait is that seek, unless it lasts. */
  noteSeek(): void;
  /** The last playhead the player reported, seconds. */
  positionSec(): number;
}

/** Feeds the player's events to the tracker. */
export function watchNativeQoEMarks(player: QoEMarksPlayer, tracker: QoEMarkTracker, now: () => number = () => Date.now()): NativeQoEMarksWatch {
  let status = "";
  let isPlaying = false;
  let started = false;
  let lastPos = 0;
  let lastPosAt: number | null = null;
  let stoppedAt = -Infinity;
  let seekNotedAt = -Infinity;

  const read = <T,>(get: () => T | undefined, fallback: T): T => {
    try {
      return get() ?? fallback;
    } catch {
      return fallback; // released
    }
  };
  const playhead = () => read(() => player.currentTime, lastPos);
  const jumped = (pos: number) => {
    if (lastPosAt == null) return false;
    const expected = lastPos + (isPlaying ? (now() - lastPosAt) / 1000 : 0);
    return Math.abs(pos - expected) > SEEK_JUMP_SEC;
  };

  const timeSub = player.addListener("timeUpdate", (ev: { currentTime: number }) => {
    lastPos = ev.currentTime;
    lastPosAt = now();
  });
  const sourceSub = player.addListener("sourceChange", () => tracker.loadStart());
  const statusSub = player.addListener("statusChange", (ev: { status: string }) => {
    status = ev.status;
    if (ev.status !== "loading") return;
    if (!started) {
      tracker.loadStart();
      return;
    }
    const pos = playhead();
    const t = now();
    const paused = !isPlaying && t - stoppedAt > STOP_BEFORE_WAIT_MS;
    const seeking = jumped(pos);
    const nudge = !seeking && t - seekNotedAt <= NOTED_SEEK_WINDOW_MS;
    seekNotedAt = -Infinity;
    tracker.waiting(pos, { seeking, paused, nudge });
  });
  const playSub = player.addListener("playingChange", (ev: { isPlaying: boolean }) => {
    isPlaying = ev.isPlaying;
    const pos = playhead();
    if (ev.isPlaying) {
      // Playback leaves from here: the time spent waiting is not a jump.
      lastPos = pos;
      lastPosAt = now();
      started = true;
      tracker.playing(pos);
      return;
    }
    stoppedAt = now();
    if (status !== "loading") tracker.pause();
  });

  // The player may be under way before the screen listens.
  status = read(() => player.status, "");
  if (read(() => player.playing, false)) {
    // Already playing: started, with no startup to measure.
    isPlaying = true;
    started = true;
    tracker.playing(playhead());
  } else if (status === "idle" || status === "loading" || status === "readyToPlay") {
    tracker.loadStart();
  }

  return {
    stop() {
      timeSub.remove();
      sourceSub.remove();
      statusSub.remove();
      playSub.remove();
    },
    noteSeek() {
      seekNotedAt = now();
    },
    positionSec: () => playhead(),
  };
}

export interface NativeQoEMarks {
  /** The player gave up (the screen's error state): files the fatal mark. */
  fatal(code: string): void;
  /** The screen seeks by itself, e.g. the resume nudge. */
  noteSeek(): void;
}

/** Reports the startup, stall and fatal marks of the play session `sessionId`. */
export function useQoEMarks(player: QoEMarksPlayer | null | undefined, mediaId: string, sessionId: string | null | undefined): NativeQoEMarks {
  const ref = useRef<{ tracker: QoEMarkTracker; watch: NativeQoEMarksWatch } | null>(null);
  useEffect(() => {
    if (!player || !mediaId || !sessionId) return;
    const tracker = createQoEMarkTracker(createQoEMarkSender(mediaId, sessionId));
    const watch = watchNativeQoEMarks(player, tracker);
    const cur = { tracker, watch };
    ref.current = cur;
    return () => {
      watch.stop();
      if (ref.current === cur) ref.current = null;
    };
  }, [player, mediaId, sessionId]);
  return useMemo(() => ({
    fatal: (code: string) => {
      const cur = ref.current;
      cur?.tracker.fatal(code, cur.watch.positionSec());
    },
    noteSeek: () => ref.current?.watch.noteSeek(),
  }), []);
}
