import { useEffect, useState } from "react";

/**
 * How long a player says "subtitles are being prepared". The extraction can
 * run for minutes on a large file without a block index; the notice only has
 * to say it started, then leave the picture alone - the cues appear by
 * themselves once the track is ready.
 */
export const SUBTITLE_PREPARING_NOTICE_MS = 5000;

/**
 * `active`, but only for the first `ms` of each stretch it stays true. A new
 * stretch starts when `active` turns true again or when `key` changes while it
 * is true (another track being prepared in turn).
 */
export function useBriefFlag(active: boolean, ms: number, key: string = ""): boolean {
  const [stretch, setStretch] = useState({ active, key });
  const [expired, setExpired] = useState(false);
  // A new stretch resets the expiry during render, the documented way to
  // derive state from a prop change without an extra effect pass.
  if (stretch.active !== active || stretch.key !== key) {
    setStretch({ active, key });
    setExpired(false);
  }
  useEffect(() => {
    if (!active) return;
    const timer = setTimeout(() => setExpired(true), ms);
    return () => clearTimeout(timer);
  }, [active, key, ms]);
  return active && !expired;
}
