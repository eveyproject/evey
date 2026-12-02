import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { ALIVE_BEACON_MS, createAliveHeartbeat, createFrameDropTracker, formatFrameQuality, postPlayerEvent, postPlayerEventQuery, readHeapMB } from "./receiverBeacon";

// Why these tests exist: the telemetry was meant to name the cause of cast
// deaths on the TV side. It NEVER did, twice in a row - once a CLEAN stop
// produced neither cast_receiver_finished nor cast_receiver_shutdown, and
// another time the TV's death left no trace. A fetch() loses the race against
// the receiver page teardown: sendBeacon is designed precisely to survive that
// teardown. And without a periodic heartbeat, a TV that dies silently stays
// invisible: the last proof of life becomes the timestamp of its death.

describe("postPlayerEvent - the beacon must survive the page teardown", () => {
  it("prefers sendBeacon when it is available", () => {
    const sendBeacon = vi.fn(() => true);
    const fetchFn = vi.fn();
    const how = postPlayerEvent("https://srv/api/v1/media/m1/player-event?token=t", { type: "cast_receiver_shutdown" }, { sendBeacon, fetchFn });
    expect(how).toBe("beacon");
    expect(sendBeacon).toHaveBeenCalledTimes(1);
    expect(fetchFn).not.toHaveBeenCalled();
    const [url, body] = sendBeacon.mock.calls[0] as unknown as [string, string];
    expect(url).toContain("/player-event?token=t");
    expect(JSON.parse(body).type).toBe("cast_receiver_shutdown");
  });

  it("falls back to fetch keepalive if sendBeacon refuses the payload", () => {
    const sendBeacon = vi.fn(() => false); // queue full: the spec returns false
    const fetchFn = vi.fn(() => Promise.resolve());
    const how = postPlayerEvent("https://srv/api/v1/media/m1/player-event?token=t", { type: "cast_receiver_error" }, { sendBeacon, fetchFn });
    expect(how).toBe("fetch");
    expect(fetchFn).toHaveBeenCalledTimes(1);
    const init = fetchFn.mock.calls[0][1] as RequestInit;
    expect(init.keepalive).toBe(true);
    expect(init.credentials).toBe("omit");
    expect(init.method).toBe("POST");
  });

  it("falls back to fetch when sendBeacon does not exist", () => {
    const fetchFn = vi.fn(() => Promise.resolve());
    expect(postPlayerEvent("https://srv/x/player-event", { type: "t" }, { fetchFn })).toBe("fetch");
  });

  it("never throws: telemetry does not break playback", () => {
    const sendBeacon = vi.fn(() => { throw new Error("boom"); });
    const fetchFn = vi.fn(() => { throw new Error("boom"); });
    expect(() => postPlayerEvent("https://srv/x/player-event", { type: "t" }, { sendBeacon, fetchFn })).not.toThrow();
    expect(postPlayerEvent("https://srv/x/player-event", { type: "t" }, { sendBeacon, fetchFn })).toBe("dropped");
  });

  it("without a url, nothing is sent", () => {
    const sendBeacon = vi.fn(() => true);
    expect(postPlayerEvent(null, { type: "t" }, { sendBeacon })).toBe("dropped");
    expect(sendBeacon).not.toHaveBeenCalled();
  });
});

describe("createAliveHeartbeat - the last proof of life dates the TV's death", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("beats at the announced cadence while it runs", () => {
    const send = vi.fn();
    const hb = createAliveHeartbeat(send);
    hb.start();
    expect(send).not.toHaveBeenCalled(); // no immediate beat: the LOAD just emitted one
    vi.advanceTimersByTime(ALIVE_BEACON_MS * 3);
    expect(send).toHaveBeenCalledTimes(3);
  });

  it("stop halts cleanly", () => {
    const send = vi.fn();
    const hb = createAliveHeartbeat(send);
    hb.start();
    vi.advanceTimersByTime(ALIVE_BEACON_MS);
    hb.stop();
    vi.advanceTimersByTime(ALIVE_BEACON_MS * 5);
    expect(send).toHaveBeenCalledTimes(1);
  });

  it("a double start does not double the cadence", () => {
    const send = vi.fn();
    const hb = createAliveHeartbeat(send);
    hb.start();
    hb.start();
    vi.advanceTimersByTime(ALIVE_BEACON_MS * 2);
    expect(send).toHaveBeenCalledTimes(2);
  });

  it("stays under the server rate limit (burst 20, refill 30/s)", () => {
    // playerEventRL = NewWithBurst(20, 30.0) server-side: one beat every 30 s
    // leaves the burst intact even over a whole movie.
    expect(ALIVE_BEACON_MS).toBeGreaterThanOrEqual(30_000);
  });
});

describe("readHeapMB - the JS heap size rides on every beat", () => {
  it("converts usedJSHeapSize to whole MB", () => {
    expect(readHeapMB({ memory: { usedJSHeapSize: 150 * 1024 * 1024 } })).toBe(150);
  });

  it("returns -1 when the runtime does not expose performance.memory", () => {
    expect(readHeapMB({})).toBe(-1);
    expect(readHeapMB({ memory: {} })).toBe(-1);
    expect(readHeapMB({ memory: { usedJSHeapSize: Number.NaN } })).toBe(-1);
    expect(readHeapMB({ memory: { usedJSHeapSize: -5 } })).toBe(-1);
  });

  it("never throws, even on a hostile object", () => {
    const trap = new Proxy({}, { get() { throw new Error("boom"); } });
    expect(readHeapMB(trap)).toBe(-1);
  });
});

describe("postPlayerEventQuery", () => {
  const mkResp = (status: number, body?: unknown) => ({
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  });

  it("returns the pending admin command carried by the response", async () => {
    const cmd = await postPlayerEventQuery(
      "https://srv/api/v1/media/m1/player-event?token=t",
      { type: "cast_receiver_alive", posSec: 42 },
      async () => mkResp(200, { command: "pause" }),
    );
    expect(cmd).toBe("pause");
  });

  it("returns null on the bare 204 (no pending command)", async () => {
    const cmd = await postPlayerEventQuery("https://srv/e", { type: "cast_receiver_alive" }, async () => mkResp(204));
    expect(cmd).toBeNull();
  });

  it("swallows network errors and malformed bodies - telemetry never breaks playback", async () => {
    expect(await postPlayerEventQuery("https://srv/e", { type: "cast_receiver_alive" }, async () => {
      throw new Error("net down");
    })).toBeNull();
    expect(await postPlayerEventQuery("https://srv/e", { type: "cast_receiver_alive" }, async () => mkResp(200, { command: 7 }))).toBeNull();
    expect(await postPlayerEventQuery(null, { type: "cast_receiver_alive" }, async () => mkResp(200, { command: "pause" }))).toBeNull();
  });

  // The pause flag is the only thing that tells the server a paused
  // television from a stalled one: the playhead stops moving in both cases,
  // and the beat continues in both cases. Lost here, every pause would be
  // read as a stall and the session killed.
  it("carries the paused flag on the alive beat", async () => {
    let captured: RequestInit | undefined;
    await postPlayerEventQuery("https://srv/e", { type: "cast_receiver_alive", posSec: 42, paused: true }, async (_u, init) => {
      captured = init;
      return mkResp(204);
    });
    expect(JSON.parse(String(captured?.body)).paused).toBe(true);
  });

  it("defaults paused to false rather than omitting it", async () => {
    let captured: RequestInit | undefined;
    await postPlayerEventQuery("https://srv/e", { type: "cast_receiver_alive" }, async (_u, init) => {
      captured = init;
      return mkResp(204);
    });
    expect(JSON.parse(String(captured?.body)).paused).toBe(false);
  });

  it("keeps the CORS-simple shape: string body, no Content-Type header", async () => {
    let captured: RequestInit | undefined;
    await postPlayerEventQuery("https://srv/e", { type: "cast_receiver_alive" }, async (_u, init) => {
      captured = init;
      return mkResp(204);
    });
    expect(typeof captured?.body).toBe("string");
    expect(captured?.headers).toBeUndefined();
    expect(captured?.credentials).toBe("omit");
  });
});

// Why this block exists: a cast FROZE with a FULL buffer, position at 1.000x
// for 5 min 30 then stuck. Every server-side measure cleared the delivery
// (366 s served in 335 s, 100% HTTP 200, timestamps exact to the
// millisecond) - the one thing nobody measured was what the box's DECODER did
// with the bytes. getVideoPlaybackQuality() is the answer: dropped frames
// climbing while the position advances at 1x prove a decoder falling behind.
describe("createFrameDropTracker - naming a decoder that falls behind", () => {
  const videoWith = (dropped: number, total: number) => ({
    getVideoPlaybackQuality: () => ({ droppedVideoFrames: dropped, totalVideoFrames: total }),
  });

  it("returns the total and the delta since the previous beat", () => {
    const t = createFrameDropTracker();
    expect(t.sample(videoWith(0, 720))).toEqual({ dropped: 0, total: 720, droppedDelta: 0, totalDelta: 720 });
    expect(t.sample(videoWith(31, 1440))).toEqual({ dropped: 31, total: 1440, droppedDelta: 31, totalDelta: 720 });
    expect(t.sample(videoWith(94, 2100))).toEqual({ dropped: 94, total: 2100, droppedDelta: 63, totalDelta: 660 });
  });

  it("restarts from zero when the counters go backwards (new element after a load)", () => {
    const t = createFrameDropTracker();
    t.sample(videoWith(50, 5000));
    expect(t.sample(videoWith(2, 300))).toEqual({ dropped: 2, total: 300, droppedDelta: 2, totalDelta: 300 });
  });

  it("returns -1 everywhere when the runtime exposes nothing, without ever throwing", () => {
    const t = createFrameDropTracker();
    const blind = { dropped: -1, total: -1, droppedDelta: -1, totalDelta: -1 };
    expect(t.sample(null)).toEqual(blind);
    expect(t.sample({})).toEqual(blind);
    expect(t.sample({ getVideoPlaybackQuality: () => { throw new Error("torn down"); } })).toEqual(blind);
    expect(t.sample({ getVideoPlaybackQuality: () => ({}) })).toEqual(blind);
  });

  it("a measurement gap does not break the delta baseline", () => {
    const t = createFrameDropTracker();
    t.sample(videoWith(10, 1000));
    t.sample(null); // element ripped out for half a second
    expect(t.sample(videoWith(12, 1700))).toEqual({ dropped: 12, total: 1700, droppedDelta: 2, totalDelta: 700 });
  });

  it("formatFrameQuality fits the 200-character budget of the details field", () => {
    expect(formatFrameQuality({ dropped: 94, total: 2100, droppedDelta: 63, totalDelta: 660 })).toBe("drop=63/660 dropTot=94");
    expect(formatFrameQuality({ dropped: -1, total: -1, droppedDelta: -1, totalDelta: -1 })).toBe("drop=-");
  });
});
