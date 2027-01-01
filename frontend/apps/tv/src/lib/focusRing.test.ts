import { describe, expect, it } from "vitest";
import { FOCUS_ZOOM, FOCUS_ZOOM_MAX_GROWTH, focusZoomFor } from "./focusRing";

describe("focusZoomFor", () => {
  it("keeps the usual zoom for a poster", () => {
    expect(focusZoomFor(160)).toBe(FOCUS_ZOOM);
    expect(focusZoomFor(400)).toBe(FOCUS_ZOOM);
  });

  it("never lets a row as wide as the screen grow past its side padding", () => {
    for (const width of [600, 1152, 1900]) {
      const growth = (width * (focusZoomFor(width) - 1)) / 2;
      expect(growth).toBeLessThanOrEqual(FOCUS_ZOOM_MAX_GROWTH + 0.5);
      expect(focusZoomFor(width)).toBeGreaterThan(1);
    }
  });

  it("falls back to the usual zoom before the card is measured", () => {
    expect(focusZoomFor(0)).toBe(FOCUS_ZOOM);
    expect(focusZoomFor(Number.NaN)).toBe(FOCUS_ZOOM);
  });
});
