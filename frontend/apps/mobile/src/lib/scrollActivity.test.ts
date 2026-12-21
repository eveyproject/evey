import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { noteScrollActivity, SCROLL_QUIET_MS, useScrollActive } from "./scrollActivity";

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  act(() => vi.runAllTimers());
  vi.useRealTimers();
});

describe("scroll activity", () => {
  it("is active while the scroller moves, and at rest a moment after its last event", () => {
    const { result } = renderHook(() => useScrollActive());
    expect(result.current).toBe(false);
    act(() => noteScrollActivity());
    expect(result.current).toBe(true);
    act(() => vi.advanceTimersByTime(SCROLL_QUIET_MS - 1));
    act(() => noteScrollActivity());
    act(() => vi.advanceTimersByTime(SCROLL_QUIET_MS - 1));
    expect(result.current).toBe(true);
    act(() => vi.advanceTimersByTime(1));
    expect(result.current).toBe(false);
  });
});
