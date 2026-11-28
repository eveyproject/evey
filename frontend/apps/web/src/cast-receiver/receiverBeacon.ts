// receiverBeacon.ts - the transport layer of the Cast receiver telemetry.
//
// Why it is separate from main.ts: main.ts cannot be tested (it touches the
// CAF `cast` global on import), and this is precisely the layer that failed
// silently twice. A CLEAN server-side stop of the cast produced NEITHER
// cast_receiver_finished NOR cast_receiver_shutdown, and another time the TV's
// death left no trace either. A fetch() fired while the platform tears the
// page down loses the race: sendBeacon exists for that, the user agent takes
// the request over and delivers it AFTER the document is dead.
//
// The periodic heartbeat answers the other half of the problem: a TV that dies
// without sending anything stays invisible. With a heartbeat, its LAST proof
// of life dates its death to within half a minute, without depending on it
// still having time to talk.

export interface PlayerEventPayload {
  type: string;
  details?: string;
  fatal?: boolean;
  code?: number;
  variant?: number;
  segment?: number;
  posSec?: number;
  // paused: on an alive heartbeat, the player's REAL state. The server cannot
  // otherwise tell a pause from a stall - in both cases the playhead stops
  // moving - and it lets the session die in the second case, which it must
  // not do in the first.
  paused?: boolean;
}

export interface BeaconTransport {
  // Signature of navigator.sendBeacon: false = the agent refused the payload.
  sendBeacon?: (url: string, body: string) => boolean;
  fetchFn?: (url: string, init: RequestInit) => unknown;
}

export type BeaconOutcome = "beacon" | "fetch" | "dropped";

// Alive heartbeat cadence. 30 s sits well under the server rate limit
// (playerEventRL = burst 20, refill 30/s) while dating a death to within half
// a minute, and stays quiet in the logs over a whole movie.
export const ALIVE_BEACON_MS = 30_000;

// postPlayerEvent sends ONE beacon. The body stays a plain string, with no
// Content-Type header: that keeps the request "simple" in the CORS sense (no
// OPTIONS preflight to handle server-side), for sendBeacon and the fetch
// fallback alike. Auth is the stream token carried by the url.
export function postPlayerEvent(
  url: string | null,
  payload: PlayerEventPayload,
  transport: BeaconTransport,
): BeaconOutcome {
  if (!url) return "dropped";
  const body = JSON.stringify({
    type: payload.type,
    details: (payload.details ?? "").slice(0, 200),
    fatal: payload.fatal ?? false,
    code: payload.code ?? 0,
    variant: payload.variant ?? 0,
    segment: payload.segment ?? 0,
    posSec: payload.posSec ?? 0,
    paused: payload.paused ?? false,
  });
  try {
    if (transport.sendBeacon?.(url, body)) return "beacon";
  } catch {
    /* agent without a usable sendBeacon: try the fallback */
  }
  try {
    if (transport.fetchFn) {
      transport.fetchFn(url, { method: "POST", mode: "cors", credentials: "omit", keepalive: true, body });
      return "fetch";
    }
  } catch {
    /* telemetry never breaks playback */
  }
  return "dropped";
}

export interface AliveHeartbeat {
  start(): void;
  stop(): void;
}

// postPlayerEventQuery sends a beacon via fetch and READS the response: the
// server slips the pending admin command ("pause", "play", "stop",
// "message:<txt>") into the body of the alive beat - this is how the admin
// panel drives a TV whose phone is frozen. Null = no command (204), network
// error, or no url. Reserved for ALIVE beats: death events stay on sendBeacon
// (postPlayerEvent), which alone survives the page teardown.
export async function postPlayerEventQuery(
  url: string | null,
  payload: PlayerEventPayload,
  fetchFn: (url: string, init: RequestInit) => Promise<{ ok: boolean; status: number; json(): Promise<unknown> }>,
): Promise<string | null> {
  if (!url) return null;
  const body = JSON.stringify({
    type: payload.type,
    details: (payload.details ?? "").slice(0, 200),
    fatal: payload.fatal ?? false,
    code: payload.code ?? 0,
    variant: payload.variant ?? 0,
    segment: payload.segment ?? 0,
    posSec: payload.posSec ?? 0,
    paused: payload.paused ?? false,
  });
  try {
    // Plain string body without Content-Type: a "simple" CORS request, no
    // preflight, like postPlayerEvent.
    const resp = await fetchFn(url, { method: "POST", mode: "cors", credentials: "omit", body });
    if (!resp.ok || resp.status === 204) return null;
    const data = (await resp.json()) as { command?: unknown };
    return typeof data.command === "string" && data.command !== "" ? data.command : null;
  } catch {
    return null; // telemetry never breaks playback
  }
}

// readHeapMB reports the JS heap in MB, or -1 when the runtime does not
// expose it. Chrome's non-standard performance.memory is exactly what a cast
// device runs. Motivation (2026-07-28): the receiver died 3-4 minutes into
// every cast with NO event at all - the signature of a platform memory kill.
// Riding the heap size on each alive beacon turns the next ordinary cast into
// the experiment: a heap that climbs toward the death is the proof, a flat
// one is the refutation.
export function readHeapMB(perf?: unknown): number {
  try {
    const p = (perf ?? (typeof performance !== "undefined" ? performance : undefined)) as
      | { memory?: { usedJSHeapSize?: number } }
      | undefined;
    const used = p?.memory?.usedJSHeapSize;
    if (typeof used !== "number" || !isFinite(used) || used < 0) return -1;
    return Math.round(used / (1024 * 1024));
  } catch {
    return -1;
  }
}

// createAliveHeartbeat does NOT beat immediately on start: the
// cast_receiver_loaded that just went out is already the proof of life at
// time zero, a beat glued to it would say nothing more.
export function createAliveHeartbeat(send: () => void, intervalMs = ALIVE_BEACON_MS): AliveHeartbeat {
  let timer: ReturnType<typeof setInterval> | null = null;
  return {
    start() {
      if (timer !== null) return; // a double start must not double the cadence
      timer = setInterval(send, intervalMs);
    },
    stop() {
      if (timer === null) return;
      clearInterval(timer);
      timer = null;
    },
  };
}

// FrameQuality - what the box's DECODER did with the bytes it was served, not
// what the network delivered. Totals since the start of the element, plus the
// delta since the previous beat. -1 everywhere = the runtime exposes nothing
// (no conclusion possible, above all not "0 dropped").
export interface FrameQuality {
  dropped: number;
  total: number;
  droppedDelta: number;
  totalDelta: number;
}

export interface FrameDropTracker {
  sample(video: unknown): FrameQuality;
}

const BLIND_QUALITY: FrameQuality = { dropped: -1, total: -1, droppedDelta: -1, totalDelta: -1 };

// createFrameDropTracker follows getVideoPlaybackQuality() from one beat to
// the next. Motivation: a cast froze with a FULL buffer, position at 1.000x,
// 100% HTTP 200 - every server-side measure cleared the delivery, and the one
// that would have settled it was missing. Dropped frames climbing while the
// position advances name a decoder that is falling behind; a flat counter
// clears it.
export function createFrameDropTracker(): FrameDropTracker {
  let lastDropped: number | null = null;
  let lastTotal: number | null = null;
  return {
    sample(video: unknown): FrameQuality {
      let dropped: number;
      let total: number;
      try {
        const q = (video as { getVideoPlaybackQuality?: () => unknown } | null)?.getVideoPlaybackQuality?.() as
          | { droppedVideoFrames?: number; totalVideoFrames?: number }
          | undefined;
        dropped = Number(q?.droppedVideoFrames);
        total = Number(q?.totalVideoFrames);
      } catch {
        return BLIND_QUALITY; // element ripped out mid-teardown
      }
      if (!isFinite(dropped) || !isFinite(total) || dropped < 0 || total < 0) return BLIND_QUALITY;
      // A counter that goes BACKWARDS = new element (next load): the baseline
      // restarts from zero rather than yielding a negative delta.
      const baseDropped = lastDropped !== null && lastDropped <= dropped ? lastDropped : 0;
      const baseTotal = lastTotal !== null && lastTotal <= total ? lastTotal : 0;
      lastDropped = dropped;
      lastTotal = total;
      return { dropped, total, droppedDelta: dropped - baseDropped, totalDelta: total - baseTotal };
    },
  };
}

// formatFrameQuality - the delta first (it is what dates the trouble), the
// total after. The server's details field is capped at 200 characters.
export function formatFrameQuality(q: FrameQuality): string {
  if (q.total < 0) return "drop=-";
  return `drop=${q.droppedDelta}/${q.totalDelta} dropTot=${q.dropped}`;
}
