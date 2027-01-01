/** The ring a focusable card adds around a numeric width or height. */
export const FOCUS_RING_WIDTH = 3;

/** How much a focused card grows. */
export const FOCUS_ZOOM = 1.05;

/** The most a focused card grows on each side, in dp. */
export const FOCUS_ZOOM_MAX_GROWTH = 10;

/**
 * The zoom of a focused card whose longest side is `size` dp: the usual one,
 * lowered for a card so large that it would grow past the room screens leave
 * around their content.
 */
export function focusZoomFor(size: number): number {
  if (!(size > 0)) return FOCUS_ZOOM;
  const capped = 1 + (2 * FOCUS_ZOOM_MAX_GROWTH) / size;
  return Math.min(FOCUS_ZOOM, Math.round(capped * 1000) / 1000);
}
