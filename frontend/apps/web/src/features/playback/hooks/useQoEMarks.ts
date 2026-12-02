import { useEffect, useMemo, useRef } from "react";
import { createQoEMarkSender, createQoEMarkTracker, type QoEMarkTracker } from "@evey/client";

// The web player's startup, stall and fatal marks (see @evey/client
// lib/qoeMarks for what each one measures), read off the video element's
// events. The apps feed the same tracker from expo-video's.

/** Feeds the element's events to the tracker; returns the cleanup. */
export function watchQoEMarks(video: HTMLVideoElement, tracker: QoEMarkTracker, positionSec: () => number): () => void {
  const onLoadStart = () => tracker.loadStart();
  const onWaiting = () => tracker.waiting(positionSec(), { seeking: video.seeking, paused: video.paused });
  const onSeeking = () => tracker.seeking();
  const onPlaying = () => tracker.playing(positionSec());
  const onPause = () => tracker.pause();

  video.addEventListener("loadstart", onLoadStart);
  video.addEventListener("waiting", onWaiting);
  video.addEventListener("seeking", onSeeking);
  video.addEventListener("playing", onPlaying);
  video.addEventListener("pause", onPause);
  // The element may already be loading when the hook attaches.
  if (video.networkState === HTMLMediaElement.NETWORK_LOADING) tracker.loadStart();
  return () => {
    video.removeEventListener("loadstart", onLoadStart);
    video.removeEventListener("waiting", onWaiting);
    video.removeEventListener("seeking", onSeeking);
    video.removeEventListener("playing", onPlaying);
    video.removeEventListener("pause", onPause);
  };
}

export interface QoEMarks {
  /** The player gave up (its error screen): files the fatal mark with a short code. */
  fatal(code: string): void;
}

/**
 * Reports the startup, stall and fatal marks of the play session `sessionId`.
 * positionSec reads the playhead off the element when asked: the player's
 * position ref is only refreshed by timeupdate, and a source rebuilt at the
 * playhead empties the element (its timeupdate says 0) without playing again
 * when the new source never loads.
 */
export function useQoEMarks(videoRef: React.RefObject<HTMLVideoElement | null>, mediaId: string, sessionId: string, positionSec: () => number): QoEMarks {
  const posRef = useRef(positionSec);
  posRef.current = positionSec;
  const trackerRef = useRef<QoEMarkTracker | null>(null);
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !mediaId || !sessionId) return;
    const tracker = createQoEMarkTracker(createQoEMarkSender(mediaId, sessionId), () => performance.now());
    trackerRef.current = tracker;
    const stop = watchQoEMarks(video, tracker, () => posRef.current());
    return () => {
      stop();
      if (trackerRef.current === tracker) trackerRef.current = null;
    };
  }, [videoRef, mediaId, sessionId]);
  return useMemo(() => ({ fatal: (code: string) => trackerRef.current?.fatal(code, posRef.current()) }), []);
}
