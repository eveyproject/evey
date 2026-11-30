import { describe, expect, it, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import { eveyFetch } from "@evey/api";
import { MIN_STALL_MS, createQoEMarkTracker, type QoEMarkKind } from "@evey/client";
import { useQoEMarks, watchQoEMarks } from "./useQoEMarks";

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  eveyFetch: vi.fn(() => Promise.resolve()),
}));

function setup() {
  const video = document.createElement("video");
  let clock = 1000;
  let pos = 0;
  let seeking = false;
  let paused = false;
  Object.defineProperty(video, "seeking", { get: () => seeking });
  Object.defineProperty(video, "paused", { get: () => paused });
  const sent: { kind: QoEMarkKind; ms: number; pos: number; code?: string }[] = [];
  const tracker = createQoEMarkTracker((m) => sent.push({ kind: m.kind, ms: m.durationMs, pos: m.posSec, ...(m.errorCode ? { code: m.errorCode } : {}) }), () => clock);
  const stop = watchQoEMarks(video, tracker, () => pos);
  const fire = (type: string) => video.dispatchEvent(new Event(type));
  return {
    video, sent, stop, fire, tracker,
    advance: (ms: number) => { clock += ms; },
    at: (p: number) => { pos = p; },
    setSeeking: (v: boolean) => { seeking = v; },
    setPaused: (v: boolean) => { paused = v; },
  };
}

describe("watchQoEMarks", () => {
  it("reports the startup from loadstart to the first frame, then each stall with its length and position", () => {
    const t = setup();
    t.fire("loadstart");
    t.advance(840);
    t.fire("playing");
    t.at(61.5);
    t.fire("waiting");
    t.advance(2350);
    t.fire("playing");
    expect(t.sent).toEqual([
      { kind: "qoe_startup", ms: 840, pos: 0 },
      { kind: "qoe_stall", ms: 2350, pos: 61.5 },
    ]);
  });

  it("does not count a seek, a new source or a wait shorter than the minimum as a stall", () => {
    const t = setup();
    t.fire("loadstart");
    t.fire("playing");
    t.setSeeking(true);
    t.fire("waiting");
    t.advance(3000);
    t.setSeeking(false);
    t.fire("playing");
    t.fire("waiting");
    t.fire("seeking");
    t.advance(3000);
    t.fire("playing");
    t.fire("waiting");
    t.fire("loadstart");
    t.advance(3000);
    t.fire("playing");
    t.fire("waiting");
    t.advance(MIN_STALL_MS - 1);
    t.fire("playing");
    expect(t.sent.map((s) => s.kind)).toEqual(["qoe_startup"]);
  });

  it("ends a stall the viewer pauses, and ignores a wait while paused", () => {
    const t = setup();
    t.fire("loadstart");
    t.fire("playing");
    t.fire("waiting");
    t.advance(500);
    t.fire("pause");
    t.setPaused(true);
    t.fire("waiting");
    t.advance(5000);
    t.setPaused(false);
    t.fire("playing");
    expect(t.sent.filter((s) => s.kind === "qoe_stall")).toEqual([{ kind: "qoe_stall", ms: 500, pos: 0 }]);
  });

  it("closes the stall the element is in when the player gives up", () => {
    const t = setup();
    t.fire("loadstart");
    t.fire("playing");
    t.at(95.9);
    t.fire("waiting");
    t.advance(7400);
    t.tracker.fatal("hls:http_404", 96);
    // The element emptied by the teardown says nothing more.
    t.fire("waiting");
    t.fire("playing");
    expect(t.sent.slice(1)).toEqual([
      { kind: "qoe_stall", ms: 7400, pos: 95.9 },
      { kind: "qoe_fatal", ms: 7400, pos: 96, code: "hls:http_404" },
    ]);
  });

  it("stops listening once cleaned up", () => {
    const t = setup();
    t.stop();
    t.fire("loadstart");
    t.fire("playing");
    expect(t.sent).toEqual([]);
  });
});

describe("useQoEMarks", () => {
  it("files the fatal mark of its session at the playhead read when it fails, once", () => {
    const video = document.createElement("video");
    let playhead = 0;
    const { result } = renderHook(() => useQoEMarks({ current: video }, "media-1", "ps-abc", () => playhead));
    video.dispatchEvent(new Event("loadstart"));
    video.dispatchEvent(new Event("playing"));
    playhead = 42.5;
    result.current.fatal("hls:http_404");
    result.current.fatal("hls:fragLoadError");
    const fatals = vi.mocked(eveyFetch).mock.calls.map(([cfg]) => cfg as { url: string; data: Record<string, unknown> }).filter((c) => c.data.type === "qoe_fatal");
    expect(fatals).toEqual([{
      url: "/api/v1/media/media-1/player-event",
      method: "POST",
      data: expect.objectContaining({ type: "qoe_fatal", sessionId: "ps-abc", posSec: 42.5, errorCode: "hls:http_404", durationMs: 0 }),
    }]);
  });

  it("sends nothing without a session", () => {
    vi.mocked(eveyFetch).mockClear();
    const video = document.createElement("video");
    const { result } = renderHook(() => useQoEMarks({ current: video }, "media-1", "", () => 0));
    video.dispatchEvent(new Event("loadstart"));
    video.dispatchEvent(new Event("playing"));
    result.current.fatal("hls:http_404");
    expect(eveyFetch).not.toHaveBeenCalled();
  });
});
