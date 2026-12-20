// Whether the viewer is scrolling a screen right now. A plugin's page drawn
// in that screen holds its frames meanwhile (PluginWebView framesHeld): each
// frame a page draws is one the app composes again, and the scroll is the
// moment the app needs its own.

import { useSyncExternalStore } from "react";

/** How long after the last scroll event the screen counts as at rest. */
export const SCROLL_QUIET_MS = 300;

let active = false;
let timer: ReturnType<typeof setTimeout> | null = null;
const listeners = new Set<() => void>();

function set(next: boolean) {
  if (next === active) return;
  active = next;
  listeners.forEach((l) => l());
}

/** A scroller says it moved: wire it to onScroll (with a scrollEventThrottle) and onScrollBeginDrag. */
export function noteScrollActivity(): void {
  set(true);
  if (timer) clearTimeout(timer);
  timer = setTimeout(() => {
    timer = null;
    set(false);
  }, SCROLL_QUIET_MS);
}

/** True while a screen scrolls, and for a moment after. */
export function useScrollActive(): boolean {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => active,
    () => active,
  );
}
