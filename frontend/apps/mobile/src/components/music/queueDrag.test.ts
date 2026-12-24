import { describe, expect, it } from "vitest";
import { QUEUE_ROW_HEIGHT as H, dragShift, dragTargetIndex } from "./queueDrag";

describe("dragging a row of the queue", () => {
  it("lands on the row the finger is over, never outside the list", () => {
    expect(dragTargetIndex(2, 0, 5)).toBe(2);
    expect(dragTargetIndex(2, H * 0.4, 5)).toBe(2);
    expect(dragTargetIndex(2, H * 0.6, 5)).toBe(3);
    expect(dragTargetIndex(2, -H * 1.6, 5)).toBe(0);
    expect(dragTargetIndex(2, H * 40, 5)).toBe(4);
    expect(dragTargetIndex(0, -H * 3, 5)).toBe(0);
  });

  it("the rows in between step aside, the others stay", () => {
    // row 1 dragged down to 3: rows 2 and 3 move up one slot.
    expect([0, 2, 3, 4].map((i) => dragShift(i, 1, 3))).toEqual([0, -H, -H, 0]);
    // row 3 dragged up to 1: rows 1 and 2 move down one slot.
    expect([0, 1, 2, 4].map((i) => dragShift(i, 3, 1))).toEqual([0, H, H, 0]);
    expect(dragShift(2, 1, 1)).toBe(0);
  });
});
