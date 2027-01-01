import { describe, it, expect } from "vitest";
import { revealDelta, revealTarget } from "./reveal";

describe("revealDelta", () => {
  it("leaves an element that already sits inside the margins where it is", () => {
    expect(revealDelta(200, 400, 0, 1000, 64)).toBe(0);
  });

  it("brings an element cut by the far edge a margin inside it, not flush against it", () => {
    expect(revealDelta(900, 1100, 0, 1000, 64)).toBe(164);
  });

  it("moves an element that only touches the far edge: its ring is drawn outside its box", () => {
    expect(revealDelta(800, 1000, 0, 1000, 64)).toBe(64);
  });

  it("brings an element hidden before the near edge a margin inside it", () => {
    expect(revealDelta(-50, 150, 0, 1000, 64)).toBe(-114);
  });

  it("measures from where the scroller starts on screen, not from the window", () => {
    expect(revealDelta(120, 320, 115, 1000, 64)).toBe(-59);
  });

  it("centres an element too large for both margins instead of chasing one edge", () => {
    expect(revealDelta(0, 950, 0, 1000, 64)).toBe(-25);
  });

  it("shows the start of an element larger than its scroller", () => {
    expect(revealDelta(300, 1500, 0, 1000, 64)).toBe(300);
  });
});

describe("revealTarget", () => {
  const axis = { scroll: 400, scrollMax: 3000, contentStart: 1300, contentEnd: 1500, viewSize: 1000 };

  it("goes back to the very start for an element of the first screen", () => {
    expect(revealTarget({ ...axis, contentStart: 300, contentEnd: 500 }, -300, 64)).toBe(0);
  });

  it("applies the delta in the middle of the content", () => {
    expect(revealTarget(axis, 164, 64)).toBe(564);
  });

  it("goes to the very end for an element of the last screen: what follows it is shown too", () => {
    expect(revealTarget({ ...axis, scroll: 2500, contentStart: 3700, contentEnd: 3900 }, 464, 64)).toBe(3000);
  });

  it("does not go to the end when the element would lose its margin there", () => {
    expect(revealTarget({ ...axis, scroll: 2500, contentStart: 3700, contentEnd: 3980 }, 544, 64)).toBe(3000);
    expect(revealTarget({ ...axis, scroll: 2500, scrollMax: 3600, contentStart: 3700, contentEnd: 3980, viewSize: 400 }, 544, 64)).toBe(3044);
  });

  it("stays on the element when the end would push it out of view", () => {
    expect(revealTarget({ ...axis, scroll: 2000, contentStart: 2900, contentEnd: 3100 }, 164, 64)).toBe(2164);
  });

  it("never scrolls before the start nor past the end", () => {
    expect(revealTarget({ ...axis, scroll: 10 }, -50, 64)).toBe(0);
    expect(revealTarget({ ...axis, scroll: 2990, contentStart: 2000, contentEnd: 2200 }, 500, 64)).toBe(3000);
  });
});
