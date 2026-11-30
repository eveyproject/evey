import { describe, expect, it, vi } from "vitest";
import {
  MAX_FATAL_MARKS_PER_SESSION,
  MAX_MARKS_PER_SESSION,
  MIN_STALL_MS, NUDGE_STALL_MS,
  createQoEMarkSender,
  createQoEMarkTracker,
  qoeFatalCode,
  type QoEMark,
} from "./qoeMarks";

function tracker() {
  let clock = 1000;
  const sent: QoEMark[] = [];
  const t = createQoEMarkTracker((m) => sent.push(m), () => clock);
  return { t, sent, advance: (ms: number) => { clock += ms; } };
}

describe("createQoEMarkTracker", () => {
  it("reports the startup, then each stall with its length and position", () => {
    const { t, sent, advance } = tracker();
    t.loadStart();
    advance(840);
    t.playing(0);
    t.waiting(61.5);
    advance(2350);
    t.playing(61.5);
    expect(sent).toEqual([
      { kind: "qoe_startup", durationMs: 840, posSec: 0 },
      { kind: "qoe_stall", durationMs: 2350, posSec: 61.5 },
    ]);
  });

  it("counts no stall before the first frame, while seeking, while paused, across a new source or under the floor", () => {
    const { t, sent, advance } = tracker();
    t.loadStart();
    t.waiting(0);
    advance(4000);
    t.playing(0);
    t.waiting(5, { seeking: true });
    advance(3000);
    t.playing(5);
    t.waiting(6);
    t.seeking();
    advance(3000);
    t.playing(30);
    t.waiting(31, { paused: true });
    advance(3000);
    t.playing(31);
    t.waiting(32);
    t.loadStart();
    advance(3000);
    t.playing(32);
    t.waiting(33);
    advance(MIN_STALL_MS - 1);
    t.playing(33);
    expect(sent).toEqual([{ kind: "qoe_startup", durationMs: 4000, posSec: 0 }]);
  });

  it("ends a stall the viewer pauses", () => {
    const { t, sent, advance } = tracker();
    t.loadStart();
    t.playing(0);
    t.waiting(12);
    advance(500);
    t.pause();
    advance(5000);
    t.playing(12);
    expect(sent.filter((m) => m.kind === "qoe_stall")).toEqual([{ kind: "qoe_stall", durationMs: 500, posSec: 12 }]);
  });

  it("closes the stall open when the player gives up, and says how long it had waited", () => {
    const { t, sent, advance } = tracker();
    t.loadStart();
    t.playing(0);
    t.waiting(95.9);
    advance(7400);
    t.fatal("hls:http_404", 96);
    expect(sent.slice(1)).toEqual([
      { kind: "qoe_stall", durationMs: 7400, posSec: 95.9 },
      { kind: "qoe_fatal", durationMs: 7400, posSec: 96, errorCode: "hls:http_404" },
    ]);
  });

  it("reports a failure while playing with no wait, and a failed start with the time it tried", () => {
    const a = tracker();
    a.t.loadStart();
    a.t.playing(0);
    a.advance(9000);
    a.t.fatal("media:3", 9);
    expect(a.sent[1]).toEqual({ kind: "qoe_fatal", durationMs: 0, posSec: 9, errorCode: "media:3" });

    const b = tracker();
    b.t.loadStart();
    b.advance(12000);
    b.t.fatal("hls:manifestLoadError", 0);
    expect(b.sent).toEqual([{ kind: "qoe_fatal", durationMs: 12000, posSec: 0, errorCode: "hls:manifestLoadError" }]);
  });

  it("gives up once per source: a second failure, a wait or a frame after it send nothing until a new source", () => {
    const { t, sent, advance } = tracker();
    t.loadStart();
    t.playing(0);
    t.fatal("a", 1);
    t.fatal("b", 1);
    t.waiting(1);
    advance(5000);
    t.playing(1);
    expect(sent.map((m) => m.kind)).toEqual(["qoe_startup", "qoe_fatal"]);
    t.loadStart();
    t.playing(1);
    t.waiting(2);
    advance(300);
    t.playing(2);
    t.fatal("c", 3);
    expect(sent.map((m) => m.kind)).toEqual(["qoe_startup", "qoe_fatal", "qoe_stall", "qoe_fatal"]);
  });
});

describe("createQoEMarkSender", () => {
  it("posts the mark on the session's player-event route, the code only on a fatal one", async () => {
    const post = vi.fn(() => Promise.resolve());
    const send = createQoEMarkSender("media 1", "ps-abc", post);
    send({ kind: "qoe_stall", durationMs: 2350.4, posSec: 61.5 });
    send({ kind: "qoe_fatal", durationMs: 0, posSec: -1, errorCode: "hls:fragLoadError" });
    expect(post).toHaveBeenNthCalledWith(1, "media 1", { type: "qoe_stall", details: "", fatal: false, code: 0, variant: 0, segment: 0, posSec: 61.5, sessionId: "ps-abc", durationMs: 2350 });
    expect(post).toHaveBeenNthCalledWith(2, "media 1", { type: "qoe_fatal", details: "", fatal: true, code: 0, variant: 0, segment: 0, posSec: 0, sessionId: "ps-abc", durationMs: 0, errorCode: "hls:fragLoadError" });
  });

  it("holds a wait after a nudge to a higher floor", () => {
    const { t, sent, advance } = tracker();
    t.loadStart();
    t.playing(0);
    t.waiting(5, { nudge: true });
    advance(NUDGE_STALL_MS - 1);
    t.playing(5);
    t.waiting(6, { nudge: true });
    advance(NUDGE_STALL_MS);
    t.playing(6);
    expect(sent.filter((m) => m.kind === "qoe_stall")).toEqual([{ kind: "qoe_stall", durationMs: NUDGE_STALL_MS, posSec: 6 }]);
  });

  it("sends nothing without a media or a session, and stops at the budgets", () => {
    const post = vi.fn(() => Promise.resolve());
    createQoEMarkSender("", "ps-1", post)({ kind: "qoe_startup", durationMs: 1, posSec: 0 });
    createQoEMarkSender("m", null, post)({ kind: "qoe_startup", durationMs: 1, posSec: 0 });
    expect(post).not.toHaveBeenCalled();
    const send = createQoEMarkSender("m", "ps-1", post);
    for (let i = 0; i < MAX_MARKS_PER_SESSION + 10; i++) send({ kind: "qoe_stall", durationMs: 200, posSec: i });
    // The stall budget spent, a fatal still goes, up to its own budget.
    for (let i = 0; i < MAX_FATAL_MARKS_PER_SESSION + 3; i++) send({ kind: "qoe_fatal", durationMs: 0, posSec: i, errorCode: "x" });
    expect(post).toHaveBeenCalledTimes(MAX_MARKS_PER_SESSION + MAX_FATAL_MARKS_PER_SESSION);
  });

  it("swallows a failed post", async () => {
    const post = vi.fn(() => Promise.reject(new Error("429")));
    expect(() => createQoEMarkSender("m", "ps-1", post)({ kind: "qoe_startup", durationMs: 1, posSec: 0 })).not.toThrow();
    await Promise.resolve();
  });
});

describe("qoeFatalCode", () => {
  it("keeps a short token and never a message", () => {
    expect(qoeFatalCode("hls:fragLoadError")).toBe("hls:fragLoadError");
    expect(qoeFatalCode("ERROR_CODE_IO_BAD_HTTP_STATUS")).toBe("ERROR_CODE_IO_BAD_HTTP_STATUS");
    expect(qoeFatalCode("GET https://host/a b")).toBe("GET_https:__host_a_b");
    expect(qoeFatalCode("x".repeat(80))).toHaveLength(48);
    expect(qoeFatalCode("")).toBe("unknown");
    expect(qoeFatalCode(undefined)).toBe("unknown");
  });
});
