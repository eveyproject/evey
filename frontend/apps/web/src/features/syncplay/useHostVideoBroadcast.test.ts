import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, act } from "@testing-library/react";
import { useHostVideoBroadcast } from "./useHostVideoBroadcast";

function fakeVideo(at = 12.5) {
  const v = document.createElement("video");
  let t = at;
  Object.defineProperty(v, "currentTime", { get: () => t, set: (x: number) => { t = x; } });
  return v;
}

const fire = (v: HTMLVideoElement, type: string) => v.dispatchEvent(new Event(type));
const controls = () => ({ sendPlay: vi.fn(), sendPause: vi.fn(), sendSeek: vi.fn() });

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  vi.useRealTimers();
  delete (globalThis as { cast?: unknown }).cast;
});

describe("useHostVideoBroadcast", () => {
  it("sends the host's play, pause and seek to the room", () => {
    const v = fakeVideo();
    const c = controls();
    renderHook(() => useHostVideoBroadcast(v, true, c));
    fire(v, "play");
    fire(v, "pause");
    v.currentTime = 60;
    fire(v, "seeked");
    expect(c.sendPlay).toHaveBeenCalledWith(12500);
    expect(c.sendPause).toHaveBeenCalledWith(12500);
    expect(c.sendSeek).toHaveBeenCalledWith(60000);
  });

  // A seek into an unbuffered range ends seconds after the room asked for it.
  it("does not echo a move the room made, however late its seek lands", () => {
    const v = fakeVideo();
    const c = controls();
    const { result } = renderHook(() => useHostVideoBroadcast(v, true, c));
    act(() => result.current({ playing: false, positionMs: 300_000 }));
    v.currentTime = 300;
    fire(v, "pause");
    act(() => { vi.advanceTimersByTime(3000); });
    fire(v, "seeked");
    expect(c.sendPause).not.toHaveBeenCalled();
    expect(c.sendSeek).not.toHaveBeenCalled();
    // The host's own next move goes out.
    fire(v, "play");
    expect(c.sendPlay).toHaveBeenCalledTimes(1);
  });

  it("keeps the player's own small corrections of the playhead to itself", () => {
    const v = fakeVideo(100);
    const c = controls();
    renderHook(() => useHostVideoBroadcast(v, true, c));
    fire(v, "timeupdate");
    v.currentTime = 99.2;
    fire(v, "seeked");
    expect(c.sendSeek).not.toHaveBeenCalled();
  });

  it("sends nothing while the title plays on a cast device", () => {
    (globalThis as { cast?: unknown }).cast = {
      framework: { CastContext: { getInstance: () => ({ getCastState: () => "CONNECTED" }) } },
    };
    const v = fakeVideo();
    const c = controls();
    renderHook(() => useHostVideoBroadcast(v, true, c));
    fire(v, "pause");
    fire(v, "play");
    expect(c.sendPause).not.toHaveBeenCalled();
    expect(c.sendPlay).not.toHaveBeenCalled();
  });

  it("sends nothing for a guest, or once the room is left", () => {
    const v = fakeVideo();
    const c = controls();
    const { rerender } = renderHook(({ active }) => useHostVideoBroadcast(v, active, c), { initialProps: { active: false } });
    fire(v, "play");
    rerender({ active: true });
    rerender({ active: false });
    fire(v, "pause");
    expect(c.sendPlay).not.toHaveBeenCalled();
    expect(c.sendPause).not.toHaveBeenCalled();
  });

  it("does not take the end of the title for a host pause", () => {
    const v = fakeVideo();
    Object.defineProperty(v, "ended", { value: true });
    const c = controls();
    renderHook(() => useHostVideoBroadcast(v, true, c));
    fire(v, "pause");
    expect(c.sendPause).not.toHaveBeenCalled();
  });
});
