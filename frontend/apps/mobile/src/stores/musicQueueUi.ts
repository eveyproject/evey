import { create } from "zustand";

// Whether the queue screen is open. The mini player owns the screen, and the
// music tab opens it too, so the flag lives outside both.
export const useMusicQueueUi = create<{ open: boolean; setOpen: (open: boolean) => void }>()((set) => ({
  open: false,
  setOpen: (open) => set({ open }),
}));
