import { useSyncExternalStore } from "react";

// The background videos of the native surfaces, and the one switch that
// frees them.
//
// A surface may loop a short muted video behind its figures. On a
// television that loop holds a hardware decoder, and many devices have one:
// a film that starts while the loop still holds it fails to open, or opens
// in software. So whatever starts a playback holds the gate first. Holding
// is synchronous: every playing loop gives its decoder back before
// holdSduiVideos returns, and none starts again until the hold is released.

const releasers = new Set<() => void>();
const listeners = new Set<() => void>();
let holds = 0;

/**
 * A playing background video registers how to free its decoder. Returns
 * the function that takes the registration back (the video stopped by
 * itself).
 */
export function registerSduiVideo(release: () => void): () => void {
  releasers.add(release);
  return () => {
    releasers.delete(release);
  };
}

/**
 * Frees every background video now, and keeps them from starting until the
 * returned function is called. Holds nest: the videos come back when the
 * last one is released. Calling the returned function twice counts once.
 */
export function holdSduiVideos(): () => void {
  holds++;
  for (const release of releasers) {
    try {
      release();
    } catch {
      // A decoder already gone is what was asked for.
    }
  }
  releasers.clear();
  for (const notify of listeners) notify();
  let released = false;
  return () => {
    if (released) return;
    released = true;
    holds = Math.max(0, holds - 1);
    for (const notify of listeners) notify();
  };
}

/** Whether a playback holds the gate right now. */
export function sduiVideosHeld(): boolean {
  return holds > 0;
}

function subscribe(notify: () => void): () => void {
  listeners.add(notify);
  return () => {
    listeners.delete(notify);
  };
}

/** Whether a playback holds the gate: a surface shows its poster instead of its video. */
export function useSduiVideosHeld(): boolean {
  return useSyncExternalStore(subscribe, sduiVideosHeld, sduiVideosHeld);
}

/** For tests: forgets every hold and every registered video. */
export function _resetSduiVideoGate(): void {
  holds = 0;
  releasers.clear();
  for (const notify of listeners) notify();
}
