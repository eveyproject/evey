import { afterEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { _resetSduiVideoGate, holdSduiVideos, registerSduiVideo, sduiVideosHeld, useSduiVideosHeld } from "./videoGate";

afterEach(() => _resetSduiVideoGate());

describe("the background video gate", () => {
  it("frees every playing video before holdSduiVideos returns", () => {
    const first = vi.fn();
    const second = vi.fn();
    registerSduiVideo(first);
    registerSduiVideo(second);

    holdSduiVideos();

    expect(first).toHaveBeenCalledTimes(1);
    expect(second).toHaveBeenCalledTimes(1);
    expect(sduiVideosHeld()).toBe(true);
  });

  it("frees a video once: a second hold has nothing left to free", () => {
    const release = vi.fn();
    registerSduiVideo(release);
    holdSduiVideos();
    holdSduiVideos();
    expect(release).toHaveBeenCalledTimes(1);
  });

  it("does not free a video that stopped by itself", () => {
    const release = vi.fn();
    const unregister = registerSduiVideo(release);
    unregister();
    holdSduiVideos();
    expect(release).not.toHaveBeenCalled();
  });

  it("goes on when a decoder is already gone", () => {
    const after = vi.fn();
    registerSduiVideo(() => {
      throw new Error("released");
    });
    registerSduiVideo(after);
    expect(() => holdSduiVideos()).not.toThrow();
    expect(after).toHaveBeenCalledTimes(1);
  });

  it("lets the videos back when the last hold is released, and counts a release once", () => {
    const one = holdSduiVideos();
    const two = holdSduiVideos();
    one();
    one();
    expect(sduiVideosHeld()).toBe(true);
    two();
    expect(sduiVideosHeld()).toBe(false);
  });

  it("tells a mounted surface when the gate is held and when it is not", () => {
    const { result } = renderHook(() => useSduiVideosHeld());
    expect(result.current).toBe(false);
    let resume = () => {};
    act(() => {
      resume = holdSduiVideos();
    });
    expect(result.current).toBe(true);
    act(() => resume());
    expect(result.current).toBe(false);
  });
});
