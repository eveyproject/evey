import { useCallback, useEffect, useRef } from "react";

interface HostBroadcastControls {
  sendPlay: (positionMs: number) => void;
  sendPause: (positionMs: number) => void;
  sendSeek: (positionMs: number) => void;
}

/** What the room just made this element do, so its events do not go back out. */
export interface RemoteMove {
  playing?: boolean;
  positionMs?: number;
}

// How long an applied room move is waited for: a seek into an unbuffered HLS
// range ends seconds later.
const REMOTE_MOVE_TTL_MS = 6000;
// A seek landing this close to the room's target is the room's own.
const REMOTE_SEEK_TOLERANCE_MS = 1500;
// The player moves its own playhead by small steps (a resume nudge, a
// rebuilt transcode settling): no viewer decided those, nobody is sent them.
const OWN_SEEK_MIN_MS = 2000;

// A cast session plays on the television: the local element is paused and
// held paused by the player, and those are not the host's decisions.
function casting(video: HTMLVideoElement): boolean {
  const remote = (video as HTMLVideoElement & { remote?: { state?: string } }).remote;
  if (remote?.state === "connected") return true;
  try {
    const ctx = (globalThis as { cast?: { framework?: { CastContext?: { getInstance?: () => { getCastState?: () => string } } } } })
      .cast?.framework?.CastContext?.getInstance?.();
    return ctx?.getCastState?.() === "CONNECTED";
  } catch {
    return false;
  }
}

// The host's video drives the room: its play, pause and seek go out to every
// member. A move the room made this element do (`expectRemote`, called before
// touching it) does not go back out: it is matched by the state reached and the
// position landed on, since a seek into an unbuffered range ends seconds later.
export function useHostVideoBroadcast(
  video: HTMLVideoElement | null,
  active: boolean,
  controls: HostBroadcastControls,
): (move: RemoteMove) => void {
  const pendingRef = useRef<{ playing?: boolean; positionMs?: number; at: number } | null>(null);
  const controlsRef = useRef(controls);
  controlsRef.current = controls;

  const expectRemote = useCallback((move: RemoteMove) => {
    pendingRef.current = { ...move, at: Date.now() };
  }, []);

  useEffect(() => {
    if (!video || !active) return;
    const at = () => Math.floor(video.currentTime * 1000);
    let lastMs = at();
    const pending = () => {
      const p = pendingRef.current;
      if (p && Date.now() - p.at > REMOTE_MOVE_TTL_MS) pendingRef.current = null;
      return pendingRef.current;
    };
    const onTime = () => { if (!video.seeking) lastMs = at(); };
    const onPlay = () => {
      const p = pending();
      if (p?.playing === true) { p.playing = undefined; return; }
      if (!casting(video)) controlsRef.current.sendPlay(at());
    };
    const onPause = () => {
      const p = pending();
      if (p?.playing === false) { p.playing = undefined; return; }
      // The end of the title pauses the element too; that is no host decision.
      if (!video.ended && !casting(video)) controlsRef.current.sendPause(at());
    };
    const onSeeked = () => {
      const now = at();
      const from = lastMs;
      lastMs = now;
      const p = pending();
      if (p?.positionMs !== undefined && Math.abs(now - p.positionMs) <= REMOTE_SEEK_TOLERANCE_MS) {
        p.positionMs = undefined;
        return;
      }
      if (Math.abs(now - from) < OWN_SEEK_MIN_MS || casting(video)) return;
      controlsRef.current.sendSeek(now);
    };
    video.addEventListener("timeupdate", onTime);
    video.addEventListener("play", onPlay);
    video.addEventListener("pause", onPause);
    video.addEventListener("seeked", onSeeked);
    return () => {
      video.removeEventListener("timeupdate", onTime);
      video.removeEventListener("play", onPlay);
      video.removeEventListener("pause", onPause);
      video.removeEventListener("seeked", onSeeked);
    };
  }, [video, active]);

  return expectRemote;
}
