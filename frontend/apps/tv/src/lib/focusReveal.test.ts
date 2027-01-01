import { describe, it, expect } from "vitest";
import { focusRevealOffset, FOCUS_REVEAL_MARGIN } from "./focusReveal";

const base = { offset: 0, viewportSize: 400, contentSize: 2000, margin: FOCUS_REVEAL_MARGIN };

describe("focusRevealOffset", () => {
  it("leaves the screen alone when the element shows whole with its room", () => {
    expect(focusRevealOffset({ ...base, itemStart: 100, itemSize: 100 })).toBeNull();
  });

  it("scrolls down for an element cut by the bottom edge, room included", () => {
    // Bottom at 450 of a 400 screen: 50 hidden, plus the room.
    expect(focusRevealOffset({ ...base, itemStart: 350, itemSize: 100 })).toBe(90);
  });

  it("scrolls for an element that only touches the bottom edge", () => {
    expect(focusRevealOffset({ ...base, itemStart: 300, itemSize: 100 })).toBe(40);
  });

  it("scrolls up for an element cut by the top edge, room included", () => {
    expect(focusRevealOffset({ ...base, offset: 500, itemStart: 480, itemSize: 100 })).toBe(440);
  });

  it("goes back to the very top for an element of the first screen", () => {
    // Whole on screen already, but the page's title above it is scrolled away.
    expect(focusRevealOffset({ ...base, offset: 120, itemStart: 200, itemSize: 100 })).toBe(0);
    expect(focusRevealOffset({ ...base, offset: 500, itemStart: 200, itemSize: 100 })).toBe(0);
    // With exactly its room under it, or a fraction less.
    expect(focusRevealOffset({ ...base, offset: 500, itemStart: 260, itemSize: 100.5 })).toBe(0);
    // Not from the top: its end would be under the edge there.
    expect(focusRevealOffset({ ...base, offset: 500, itemStart: 330, itemSize: 100 })).toBe(290);
  });

  it("never scrolls past the start or the end of the content", () => {
    expect(focusRevealOffset({ ...base, offset: 30, itemStart: 10, itemSize: 50 })).toBe(0);
    expect(focusRevealOffset({ ...base, offset: 1500, itemStart: 1950, itemSize: 50 })).toBe(1600);
  });

  it("shares what room is left around an element nearly as tall as the screen", () => {
    // 380 in 400: 10 on each side.
    expect(focusRevealOffset({ ...base, offset: 0, itemStart: 200, itemSize: 380 })).toBe(190);
  });

  it("shows the top of an element taller than the screen", () => {
    expect(focusRevealOffset({ ...base, offset: 0, itemStart: 300, itemSize: 600 })).toBe(300);
  });

  it("does nothing before the screen is measured", () => {
    expect(focusRevealOffset({ ...base, viewportSize: 0, itemStart: 900, itemSize: 100 })).toBeNull();
  });

  it("scrolls while the content size is not known yet", () => {
    expect(focusRevealOffset({ ...base, contentSize: 0, itemStart: 350, itemSize: 100 })).toBe(90);
  });
});
