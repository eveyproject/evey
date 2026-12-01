import { eveyFetch } from "@evey/api";

// A player's own timeline, posted on its play session so the per-session QoE
// route (/api/v1/admin/qoe/sessions/{id}) can say how long the start took,
// how often and how long playback stalled, and where it gave up. CMCD on the
// segment requests says the buffer ran dry, not for how long. Shared by the
// web player (the video element's events) and the apps (expo-video's).
//
// - startup: from the player starting to load the stream to the first frame
//   playing;
// - stall: playback waiting for data after it had started, outside a seek and
//   outside a pause, until it plays again. A wait shorter than MIN_STALL_MS (a
//   segment boundary) is not one. A new source cancels a stall in progress
//   (the wait was the reload);
// - fatal: the player gave up (its error screen). A stall open at that moment
//   is closed with it, and the fatal mark carries how long the player had been
//   waiting (that stall, or a start that never reached a first frame).

export const MIN_STALL_MS = 100;
// The apps seek in place when playback resumes (lib/resumeNudge): the short
// wait that seek costs is not a stall. One that lasts this long is the network
// failing to refill the buffer, and the viewer waits just the same.
export const NUDGE_STALL_MS = 2000;
// A broken stream could stall in a loop: past this many startup and stall
// marks per session nothing more is sent (the server's beacon rate limit is
// shared with the error reports).
export const MAX_MARKS_PER_SESSION = 120;
// Fatal marks have their own small budget, so a long stalling session still
// reports how it ended.
export const MAX_FATAL_MARKS_PER_SESSION = 5;
// The server's bound on a fatal mark's code: a short token, never a message.
export const MAX_FATAL_CODE_LEN = 48;

export type QoEMarkKind = "qoe_startup" | "qoe_stall" | "qoe_fatal";

export interface QoEMark {
  kind: QoEMarkKind;
  durationMs: number;
  posSec: number;
  /** qoe_fatal only: why the player gave up, as a short code. */
  errorCode?: string;
}

export type QoEMarkSender = (mark: QoEMark) => void;

/** Posts one player-event body for mediaId. */
export type QoEMarkPost = (mediaId: string, body: Record<string, unknown>) => Promise<unknown>;

const postPlayerEvent: QoEMarkPost = (mediaId, data) =>
  eveyFetch<void>({ url: `/api/v1/media/${encodeURIComponent(mediaId)}/player-event`, method: "POST", data });

/**
 * The code a fatal mark carries: [A-Za-z0-9_.:-], at most MAX_FATAL_CODE_LEN
 * characters. Anything else becomes "_", so a message never travels whole.
 */
export function qoeFatalCode(raw: string | null | undefined): string {
  const code = (raw ?? "").replace(/[^A-Za-z0-9_.:-]/g, "_").slice(0, MAX_FATAL_CODE_LEN);
  return code || "unknown";
}

/** Sends the marks of the play session `sessionId`; fire and forget. */
export function createQoEMarkSender(mediaId: string, sessionId: string | null | undefined, post: QoEMarkPost = postPlayerEvent): QoEMarkSender {
  let sent = 0;
  let fatals = 0;
  return (m) => {
    if (!mediaId || !sessionId) return;
    if (m.kind === "qoe_fatal") {
      if (fatals >= MAX_FATAL_MARKS_PER_SESSION) return;
      fatals++;
    } else {
      if (sent >= MAX_MARKS_PER_SESSION) return;
      sent++;
    }
    const body: Record<string, unknown> = {
      type: m.kind,
      details: "",
      fatal: m.kind === "qoe_fatal",
      code: 0,
      variant: 0,
      segment: 0,
      posSec: Math.max(0, m.posSec),
      sessionId,
      durationMs: Math.max(0, Math.round(m.durationMs)),
    };
    if (m.kind === "qoe_fatal") body.errorCode = qoeFatalCode(m.errorCode);
    post(mediaId, body).catch(() => {
      // Telemetry never breaks playback: a lost mark is a missing figure.
    });
  };
}

/** What a player adapter tells the tracker; positions in seconds. */
export interface QoEMarkTracker {
  /** A source starts loading. Starts the startup clock before the first frame; cancels an open stall. */
  loadStart(): void;
  /** The player waits for data. Not a stall before the first frame, while seeking or paused; after a nudge, only a long one. */
  waiting(posSec: number, state?: { seeking?: boolean; paused?: boolean; nudge?: boolean }): void;
  /** Frames are playing: the first time ends the startup, later an open stall. */
  playing(posSec: number): void;
  /** A seek: an open stall was the seek. */
  seeking(): void;
  /** The viewer paused: an open stall ends here. */
  pause(): void;
  /** The player gave up: closes an open stall, then sends the fatal mark. Once per source. */
  fatal(code: string, posSec: number): void;
}

export function createQoEMarkTracker(send: QoEMarkSender, now: () => number = () => Date.now()): QoEMarkTracker {
  let loadStartedAt: number | null = null;
  let started = false;
  let failed = false;
  let stallStartedAt: number | null = null;
  let stallPos = 0;
  let stallMinMs = MIN_STALL_MS;

  const endStall = () => {
    if (stallStartedAt == null) return 0;
    const ms = now() - stallStartedAt;
    stallStartedAt = null;
    if (ms >= stallMinMs) send({ kind: "qoe_stall", durationMs: ms, posSec: stallPos });
    return ms;
  };

  return {
    loadStart() {
      stallStartedAt = null;
      failed = false;
      if (!started && loadStartedAt == null) loadStartedAt = now();
    },
    waiting(posSec, state) {
      if (!started || failed || state?.seeking || state?.paused || stallStartedAt != null) return;
      stallStartedAt = now();
      stallPos = posSec;
      stallMinMs = state?.nudge ? NUDGE_STALL_MS : MIN_STALL_MS;
    },
    playing(posSec) {
      if (failed) return;
      if (!started) {
        started = true;
        if (loadStartedAt != null) send({ kind: "qoe_startup", durationMs: now() - loadStartedAt, posSec });
        return;
      }
      endStall();
    },
    seeking() {
      stallStartedAt = null;
    },
    pause() {
      endStall();
    },
    fatal(code, posSec) {
      if (failed) return;
      failed = true;
      let waitedMs = 0;
      if (stallStartedAt != null) waitedMs = endStall();
      else if (!started && loadStartedAt != null) waitedMs = now() - loadStartedAt;
      send({ kind: "qoe_fatal", durationMs: waitedMs, posSec, errorCode: code });
    },
  };
}
