import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { useBriefFlag } from "./useBriefFlag";

type Props = { active: boolean; key?: string };

beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => { vi.useRealTimers(); });

function mount(initial: Props) {
  return renderHook((p: Props) => useBriefFlag(p.active, 5000, p.key), { initialProps: initial });
}

describe("useBriefFlag", () => {
  it("is on for the given time, then off while the source stays on", () => {
    const hook = mount({ active: true });
    expect(hook.result.current).toBe(true);
    act(() => { vi.advanceTimersByTime(4999); });
    expect(hook.result.current).toBe(true);
    act(() => { vi.advanceTimersByTime(1); });
    expect(hook.result.current).toBe(false);
    act(() => { vi.advanceTimersByTime(60_000); });
    expect(hook.result.current).toBe(false);
  });

  it("is off whenever the source is off", () => {
    const hook = mount({ active: false });
    expect(hook.result.current).toBe(false);
    act(() => { vi.advanceTimersByTime(10_000); });
    expect(hook.result.current).toBe(false);
  });

  it("shows again when the source turns on anew", () => {
    const hook = mount({ active: true });
    act(() => { vi.advanceTimersByTime(6000); });
    hook.rerender({ active: false });
    hook.rerender({ active: true });
    expect(hook.result.current).toBe(true);
    act(() => { vi.advanceTimersByTime(5000); });
    expect(hook.result.current).toBe(false);
  });

  it("shows again when the key changes while the source stays on", () => {
    const hook = mount({ active: true, key: "track-1" });
    act(() => { vi.advanceTimersByTime(6000); });
    expect(hook.result.current).toBe(false);
    hook.rerender({ active: true, key: "track-2" });
    expect(hook.result.current).toBe(true);
  });

  it("goes off at once when the source does, before the time is up", () => {
    const hook = mount({ active: true });
    act(() => { vi.advanceTimersByTime(1000); });
    hook.rerender({ active: false });
    expect(hook.result.current).toBe(false);
  });
});
