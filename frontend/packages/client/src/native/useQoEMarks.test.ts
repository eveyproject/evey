import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, renderHook } from "@testing-library/react";

const eveyFetchMock = vi.fn();
vi.mock("@evey/api", () => ({ eveyFetch: (...args: unknown[]) => eveyFetchMock(...args) }));

import { MIN_STALL_MS, createQoEMarkTracker, type QoEMark } from "../lib/qoeMarks";
import { STOP_BEFORE_WAIT_MS, nativeFatalCode, useQoEMarks, watchNativeQoEMarks } from "./useQoEMarks";

// An expo-video player whose events the test fires by hand, in the order
// ExoPlayer reports them: the playback state first, then isPlaying.
function fakePlayer(init: { status?: string; playing?: boolean; currentTime?: number } = {}) {
  const listeners = new Map<string, (ev: unknown) => void>();
  const p = {
    status: init.status ?? "loading",
    playing: init.playing ?? false,
    currentTime: init.currentTime ?? 0,
    addListener: (event: string, cb: (ev: unknown) => void) => {
      listeners.set(event, cb);
      return { remove: () => listeners.delete(event) };
    },
    emit: (event: string, payload: unknown) => listeners.get(event)?.(payload),
    listeners,
    setStatus(status: string) {
      p.status = status;
      p.emit("statusChange", { status });
    },
    setPlaying(playing: boolean) {
      p.playing = playing;
      p.emit("playingChange", { isPlaying: playing });
    },
    tick(sec: number) {
      p.currentTime = sec;
      p.emit("timeUpdate", { currentTime: sec, bufferedPosition: sec + 10 });
    },
    // ExoPlayer: buffering, then not playing.
    stall() {
      p.setStatus("loading");
      p.setPlaying(false);
    },
    resume() {
      p.setStatus("readyToPlay");
      p.setPlaying(true);
    },
  };
  return p;
}

function setup(init?: Parameters<typeof fakePlayer>[0]) {
  let clock = 1000;
  const sent: QoEMark[] = [];
  const now = () => clock;
  const player = fakePlayer(init);
  const tracker = createQoEMarkTracker((m) => sent.push(m), now);
  const watch = watchNativeQoEMarks(player, tracker, now);
  return { player, tracker, watch, sent, advance: (ms: number) => { clock += ms; } };
}

describe("watchNativeQoEMarks", () => {
  it("reports the startup from the player loading to the first frame, then a stall with its length and position", () => {
    const t = setup();
    t.advance(1300);
    t.player.resume();
    t.advance(10_000);
    t.player.tick(10);
    t.advance(400);
    t.player.currentTime = 10.4;
    t.player.stall();
    t.advance(2350);
    t.player.resume();
    expect(t.sent).toEqual([
      { kind: "qoe_startup", durationMs: 1300, posSec: 0 },
      { kind: "qoe_stall", durationMs: 2350, posSec: 10.4 },
    ]);
  });

  it("counts no stall on a seek (a jump of the playhead), a seek the screen notes, a wait while paused or under the floor", () => {
    const t = setup();
    t.player.resume();
    t.player.tick(10);
    // Seek: the playhead is far from where playback would be.
    t.player.currentTime = 300;
    t.player.stall();
    t.advance(3000);
    t.player.resume();
    t.player.tick(300);
    // The resume nudge: a seek in place the screen announces.
    t.watch.noteSeek();
    t.player.stall();
    t.advance(1000);
    t.player.resume();
    t.player.tick(300);
    // Paused by the viewer, then a wait (a seek in place while paused).
    t.advance(1000);
    t.player.setPlaying(false);
    t.advance(5000);
    t.player.setStatus("loading");
    t.advance(3000);
    t.player.resume();
    t.player.tick(300);
    // Under the floor.
    t.player.stall();
    t.advance(MIN_STALL_MS - 1);
    t.player.resume();
    expect(t.sent.map((m) => m.kind)).toEqual(["qoe_startup"]);
  });

  it("counts the wait after the resume nudge when it lasts", () => {
    const t = setup();
    t.player.resume();
    t.player.tick(57);
    t.player.stall();
    t.advance(17000);
    t.player.resume();
    // The screen nudges on resume, and the network still cannot refill.
    t.watch.noteSeek();
    t.player.stall();
    t.advance(11000);
    t.player.resume();
    expect(t.sent.map((m) => [m.kind, m.durationMs])).toEqual([
      ["qoe_startup", expect.any(Number)],
      ["qoe_stall", 17000],
      ["qoe_stall", 11000],
    ]);
  });

  it("still counts a stall when the player says it stopped just before the wait", () => {
    const t = setup();
    t.player.resume();
    t.player.tick(20);
    t.player.setPlaying(false);
    t.advance(STOP_BEFORE_WAIT_MS - 50);
    t.player.setStatus("loading");
    t.advance(800);
    t.player.resume();
    expect(t.sent[1]).toEqual({ kind: "qoe_stall", durationMs: 800, posSec: 20 });
  });

  it("cancels a stall a new source interrupts", () => {
    const t = setup();
    t.player.resume();
    t.player.tick(30);
    t.player.stall();
    t.advance(2000);
    t.player.emit("sourceChange", { source: {} });
    t.advance(2000);
    t.player.resume();
    expect(t.sent.map((m) => m.kind)).toEqual(["qoe_startup"]);
  });

  it("files the fatal mark at the playhead, closing the stall the player was in", () => {
    const t = setup();
    t.player.resume();
    t.player.tick(95);
    t.player.stall();
    t.advance(7400);
    t.player.setStatus("error");
    t.tracker.fatal(nativeFatalCode("Source error: ERROR_CODE_IO_BAD_HTTP_STATUS (404)"), t.watch.positionSec());
    expect(t.sent.slice(1)).toEqual([
      { kind: "qoe_stall", durationMs: 7400, posSec: 95 },
      { kind: "qoe_fatal", durationMs: 7400, posSec: 95, errorCode: "ERROR_CODE_IO_BAD_HTTP_STATUS" },
    ]);
  });

  it("does not measure a startup it did not see begin, on a player already playing", () => {
    const t = setup({ status: "readyToPlay", playing: true, currentTime: 50 });
    t.player.tick(50);
    t.player.stall();
    t.advance(600);
    t.player.resume();
    expect(t.sent).toEqual([{ kind: "qoe_stall", durationMs: 600, posSec: 50 }]);
  });

  it("stops listening once stopped", () => {
    const t = setup();
    t.watch.stop();
    expect(t.player.listeners.size).toBe(0);
  });
});

describe("nativeFatalCode", () => {
  it("keeps the ERROR_CODE name of the message, never the message", () => {
    expect(nativeFatalCode("androidx.media3.exoplayer.ExoPlaybackException: Source error ERROR_CODE_IO_BAD_HTTP_STATUS https://host/x")).toBe("ERROR_CODE_IO_BAD_HTTP_STATUS");
    expect(nativeFatalCode("The operation couldn't be completed")).toBe("native_error");
    expect(nativeFatalCode(null)).toBe("native_error");
  });
});

describe("useQoEMarks (native)", () => {
  beforeEach(() => eveyFetchMock.mockReset().mockResolvedValue(undefined));

  it("posts the session's marks, the fatal one once with its code", () => {
    const player = fakePlayer();
    const { result } = renderHook(() => useQoEMarks(player, "m 1", "ps-xyz"));
    act(() => {
      player.resume();
      player.tick(42);
    });
    act(() => {
      result.current.fatal("ERROR_CODE_DECODING_FAILED");
      result.current.fatal("ERROR_CODE_DECODING_FAILED");
    });
    const bodies = eveyFetchMock.mock.calls.map((c) => c[0] as { url: string; data: Record<string, unknown> });
    expect(bodies.map((b) => b.data.type)).toEqual(["qoe_startup", "qoe_fatal"]);
    expect(bodies[1]).toEqual(expect.objectContaining({ url: "/api/v1/media/m%201/player-event" }));
    expect(bodies[1].data).toEqual(expect.objectContaining({ sessionId: "ps-xyz", posSec: 42, errorCode: "ERROR_CODE_DECODING_FAILED", durationMs: 0 }));
  });

  it("does nothing without a session or a player", () => {
    const player = fakePlayer();
    const { result } = renderHook(() => useQoEMarks(player, "m", null));
    expect(player.listeners.size).toBe(0);
    act(() => result.current.fatal("x"));
    renderHook(() => useQoEMarks(null, "m", "ps-1")).result.current.fatal("x");
    expect(eveyFetchMock).not.toHaveBeenCalled();
  });
});
