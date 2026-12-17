// A "watch together" guest is not signed in: instead of an account token it
// holds a stream token scoped to one media, minted by POST
// /api/v1/syncplay/join-code. It lives in a module variable: it survives the
// navigation from the code screen to the guest player, and is dropped when the
// guest leaves or the app restarts - the code is typed again to rejoin.

export interface GuestSession {
  token: string;
  roomId: string;
  mediaId: string;
}

let current: GuestSession | null = null;

export function writeGuestSession(s: GuestSession): void {
  current = s;
}

export function readGuestSession(mediaId: string): GuestSession | null {
  const s = current;
  return s && s.mediaId === mediaId && s.token && s.roomId ? s : null;
}

export function clearGuestSession(): void {
  current = null;
}
