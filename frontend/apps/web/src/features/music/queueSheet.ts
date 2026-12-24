import { useSyncExternalStore } from "react";

// Whether the phone-width queue screen is open. Two buttons open it (the
// music page's and the mini player's) and one screen shows it, so the flag
// lives outside them.
let open = false;
const listeners = new Set<() => void>();

export function setQueueSheetOpen(next: boolean) {
  if (open === next) return;
  open = next;
  listeners.forEach((l) => l());
}

export function useQueueSheetOpen(): boolean {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => open,
    () => false,
  );
}

/** True below the small breakpoint, where the queue is a screen of its own. */
export function isPhoneWidth(): boolean {
  return typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia("(max-width: 639px)").matches;
}
