/**
 * The element the player puts in fullscreen. The page wraps the player in an
 * element marked `data-player-fullscreen-root` that stays mounted from one
 * episode to the next; the player itself is rebuilt for each episode, and a
 * browser leaves fullscreen when the fullscreen element leaves the page.
 * Asking again after the change is not an option: requestFullscreen needs a
 * user gesture, and the autoplay to the next episode is none.
 */
export function fullscreenTarget(el: HTMLElement): HTMLElement {
  return el.closest<HTMLElement>("[data-player-fullscreen-root]") ?? el;
}

/** Enters fullscreen on the player's target, or leaves it. */
export function toggleFullscreenFrom(el: HTMLElement): void {
  if (!document.fullscreenElement) void fullscreenTarget(el).requestFullscreen().catch(() => {});
  else void document.exitFullscreen().catch(() => {});
}
