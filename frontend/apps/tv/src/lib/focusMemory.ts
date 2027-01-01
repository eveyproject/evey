// The element that last took the focus on the page. The home shortcut floats
// under the page, not beside it: coming back from it by geometry alone landed
// on whatever row stood nearest, not on the one left.

export type Focusable = { requestTVFocus?: () => void };

let last: Focusable | null = null;

export function rememberFocus(target: unknown): void {
  last = (target as Focusable | null) ?? last;
}

/** The element remembered now: read it when leaving the page, before another one takes the focus. */
export function rememberedFocus(): Focusable | null {
  return last;
}

/** Puts the focus back on an element read earlier; false when there is none. */
export function refocus(target: Focusable | null): boolean {
  if (!target) return false;
  try {
    target.requestTVFocus?.();
  } catch {
    // The element left with its screen: the platform's own move stands.
  }
  return true;
}

export function forgetFocus(): void {
  last = null;
}
