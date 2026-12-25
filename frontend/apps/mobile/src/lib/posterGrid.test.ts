import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const env = vi.hoisted(() => ({
  window: { width: 411, height: 914 },
  insets: { top: 24, right: 0, bottom: 24, left: 0 },
}));
vi.mock("react-native", () => ({ useWindowDimensions: () => env.window }));
vi.mock("react-native-safe-area-context", () => ({ useSafeAreaInsets: () => env.insets }));

import { posterGrid, usePosterGrid } from "./posterGrid";

type Grid = ReturnType<typeof usePosterGrid>;
const layout = (width: number) => ({ nativeEvent: { layout: { x: 0, y: 0, width, height: 300 } } }) as never;
const rowWidth = (g: Grid) => g.paddingLeft + g.columns * (g.gap + g.itemWidth) + g.gap + g.paddingRight;

function portrait() {
  env.window = { width: 411, height: 914 };
  env.insets = { top: 24, right: 0, bottom: 24, left: 0 };
}
function landscape() {
  env.window = { width: 914, height: 411 };
  env.insets = { top: 24, right: 0, bottom: 24, left: 52 };
}

describe("posterGrid", () => {
  it("keeps a phone at 3 columns with the same cell width", () => {
    const g = posterGrid(411);
    expect(g.columns).toBe(3);
    expect(g.itemWidth).toBeCloseTo((411 - 8 * 4) / 3);
  });

  it("adds columns past the widest phone and keeps posters near 170 dp", () => {
    const g = posterGrid(862);
    expect(g.columns).toBe(5);
    expect(g.itemWidth).toBeGreaterThan(150);
    expect(g.itemWidth).toBeLessThan(190);
  });

  it("honours a 2-column phone floor with a 16 dp gap (music)", () => {
    const phone = posterGrid(411, 16, 2);
    expect(phone.columns).toBe(2);
    expect(phone.itemWidth).toBeCloseTo((411 - 16 * 3) / 2);
    const tablet = posterGrid(1228, 16, 2);
    expect(tablet.columns).toBeGreaterThan(4);
    expect(tablet.itemWidth).toBeLessThan(200);
  });
});

describe("usePosterGrid", () => {
  beforeEach(portrait);

  it("follows a rotation in both directions", () => {
    landscape();
    const { result, rerender } = renderHook(() => usePosterGrid());
    act(() => result.current.onLayout(layout(914)));
    expect(result.current.columns).toBe(5);
    expect(rowWidth(result.current)).toBeCloseTo(914);

    portrait();
    rerender();
    expect(result.current.columns).toBe(3);
    expect(rowWidth(result.current)).toBeCloseTo(411);
  });

  it("starts after the camera cutout on a full-width screen", () => {
    landscape();
    const { result } = renderHook(() => usePosterGrid());
    expect(result.current.paddingLeft).toBe(52);
  });

  it("fits beside the rail and only widens the gap once the rail is hidden", () => {
    const { result } = renderHook(() => usePosterGrid({ rail: true }));
    expect(rowWidth(result.current)).toBeCloseTo(411 - 52);
    const { columns, itemWidth } = result.current;

    act(() => result.current.onLayout(layout(411)));
    expect(result.current.columns).toBe(columns);
    expect(result.current.itemWidth).toBe(itemWidth);
    expect(rowWidth(result.current)).toBeCloseTo(411);
  });

  it("puts the first poster on the requested margin", () => {
    const { result } = renderHook(() => usePosterGrid({ margin: 16 }));
    expect(result.current.paddingLeft + result.current.gap).toBeCloseTo(16);
  });
});
