import { describe, it, expect, vi, beforeEach } from "vitest";
import { forgetFocus, refocus, rememberFocus, rememberedFocus } from "./focusMemory";

describe("focusMemory", () => {
  beforeEach(() => forgetFocus());

  it("has nothing to give back before any element took the focus", () => {
    expect(rememberedFocus()).toBeNull();
    expect(refocus(rememberedFocus())).toBe(false);
  });

  it("remembers the last element that took the focus", () => {
    const first = { requestTVFocus: vi.fn() };
    const second = { requestTVFocus: vi.fn() };
    rememberFocus(first);
    rememberFocus(second);
    expect(refocus(rememberedFocus())).toBe(true);
    expect(first.requestTVFocus).not.toHaveBeenCalled();
    expect(second.requestTVFocus).toHaveBeenCalledTimes(1);
  });

  it("gives back the element read on leaving, whatever took the focus since", () => {
    const left = { requestTVFocus: vi.fn() };
    const nearest = { requestTVFocus: vi.fn() };
    rememberFocus(left);
    const origin = rememberedFocus();
    rememberFocus(nearest);
    refocus(origin);
    expect(left.requestTVFocus).toHaveBeenCalledTimes(1);
    expect(nearest.requestTVFocus).not.toHaveBeenCalled();
  });

  it("keeps the element it has when handed nothing", () => {
    const card = { requestTVFocus: vi.fn() };
    rememberFocus(card);
    rememberFocus(null);
    expect(rememberedFocus()).toBe(card);
  });

  it("survives an element that left with its screen", () => {
    expect(() => refocus({ requestTVFocus: () => { throw new Error("gone"); } })).not.toThrow();
  });
});
