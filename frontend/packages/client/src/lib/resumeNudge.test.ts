import { describe, it, expect, vi } from "vitest";
import { resumeNudger, shouldNudgeOnResume } from "./resumeNudge";

function harness() {
  const clock = { t: 1000 };
  const seekBy = vi.fn();
  const nudge = resumeNudger(seekBy, () => clock.t);
  // The order the native player reports a seek or a stall in: the status
  // first, the playing flag right behind it, both ways.
  const load = (ms: number) => {
    nudge.loading(true); clock.t += 10; nudge.playing(false);
    clock.t += ms;
    nudge.loading(false); clock.t += 10; return nudge.playing(true);
  };
  return { clock, seekBy, nudge, load };
}

describe("resume nudge", () => {
  it("qualifies only after a pause long enough for the codec to have been reset", () => {
    expect(shouldNudgeOnResume(500)).toBe(false);
    expect(shouldNudgeOnResume(4000)).toBe(true);
  });

  it("seeks in place on a long pause's resume and leaves a quick one alone", () => {
    const { clock, seekBy, nudge } = harness();
    nudge.playing(true); // initial start: never a resume
    expect(seekBy).not.toHaveBeenCalled();
    nudge.playing(false); clock.t += 1500; nudge.playing(true);
    expect(seekBy).not.toHaveBeenCalled();
    nudge.playing(false); nudge.playing(false); clock.t += 300_000;
    expect(nudge.playing(true)).toBe(true);
    expect(seekBy).toHaveBeenCalledTimes(1);
    expect(seekBy).toHaveBeenCalledWith(0.01);
    nudge.playing(true); // repeated playing=true without a pause: nothing
    expect(seekBy).toHaveBeenCalledTimes(1);
  });

  it("does not take a slow seek for a pause", () => {
    const { seekBy, nudge, load } = harness();
    nudge.playing(true);
    expect(load(7900)).toBe(false);
    expect(seekBy).not.toHaveBeenCalled();
  });

  it("does not take a slow seek for a pause when the playing flag leads the status", () => {
    const { clock, seekBy, nudge } = harness();
    nudge.playing(true);
    nudge.playing(false); clock.t += 10; nudge.loading(true);
    clock.t += 7900;
    expect(nudge.playing(true)).toBe(false);
    clock.t += 10; nudge.loading(false);
    expect(seekBy).not.toHaveBeenCalled();
  });

  it("does not answer its own seek with another one", () => {
    const { clock, seekBy, nudge, load } = harness();
    nudge.playing(true);
    nudge.playing(false); clock.t += 60_000; nudge.playing(true);
    expect(seekBy).toHaveBeenCalledTimes(1);
    // The seek in place loads for longer than the threshold on a heavy stream.
    expect(load(6000)).toBe(false);
    expect(seekBy).toHaveBeenCalledTimes(1);
  });

  it("still nudges a long pause that a seek interrupted, counted from that seek", () => {
    const { clock, seekBy, nudge } = harness();
    nudge.playing(true);
    nudge.playing(false); clock.t += 60_000;
    // A seek while paused: the player loads, then sits ready, still paused.
    nudge.loading(true); clock.t += 5000; nudge.loading(false);
    clock.t += 1500;
    expect(nudge.playing(true)).toBe(false);
    nudge.playing(false);
    nudge.loading(true); clock.t += 5000; nudge.loading(false);
    clock.t += 30_000;
    expect(nudge.playing(true)).toBe(true);
    expect(seekBy).toHaveBeenCalledTimes(1);
  });

  it("counts a pause taken during a load from the end of that load", () => {
    const { clock, seekBy, nudge } = harness();
    nudge.playing(true);
    nudge.loading(true); nudge.playing(false); clock.t += 6000; nudge.loading(false);
    clock.t += 3000;
    expect(nudge.playing(true)).toBe(false);
    nudge.loading(true); nudge.playing(false); clock.t += 6000; nudge.loading(false);
    clock.t += 4000;
    expect(nudge.playing(true)).toBe(true);
    expect(seekBy).toHaveBeenCalledTimes(1);
  });
});
