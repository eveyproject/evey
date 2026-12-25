import { useSyncExternalStore } from "react";

// The same screens as the phone: variant of main.css. For what CSS cannot
// decide alone; prefer the variant.
export const PHONE_QUERY = "(max-width: 639px), (max-height: 500px) and (pointer: coarse)";

function query(): MediaQueryList | null {
  return typeof window.matchMedia === "function" ? window.matchMedia(PHONE_QUERY) : null;
}

function subscribe(onChange: () => void) {
  const mql = query();
  mql?.addEventListener("change", onChange);
  return () => mql?.removeEventListener("change", onChange);
}

export function usePhone(): boolean {
  return useSyncExternalStore(subscribe, () => query()?.matches ?? false);
}
