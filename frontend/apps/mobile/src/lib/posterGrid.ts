import { useCallback, useState } from "react";
import { useWindowDimensions, type LayoutChangeEvent } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

// A phone shows 3 poster columns. Proportional alone, a 914 dp tablet drew 3
// posters of ~295 dp: past the widest phone the poster keeps a phone-ish size
// (~170 dp) and the grid adds columns instead.
export const POSTER_GRID_SPACING = 8;
const PHONE_COLUMNS = 3;
const TARGET_POSTER_WIDTH = 170;
const RAIL_WIDTH = 52;

export function posterGrid(contentWidth: number, spacing = POSTER_GRID_SPACING, phoneColumns = PHONE_COLUMNS) {
  const columns = Math.max(phoneColumns, Math.round(contentWidth / TARGET_POSTER_WIDTH));
  return { columns, itemWidth: (contentWidth - spacing * (columns + 1)) / columns };
}

interface PosterGridOptions {
  // The screen sits beside the nav rail ((tabs) and admin).
  rail?: boolean;
  spacing?: number;
  phoneColumns?: number;
  // Margin kept on both sides, defaults to spacing.
  margin?: number;
}

// The cells keep room for the rail even while it is hidden: only the gap follows
// it, so rows never change height under a scrolling finger.
export function usePosterGrid({
  rail = false,
  spacing = POSTER_GRID_SPACING,
  phoneColumns = PHONE_COLUMNS,
  margin = spacing,
}: PosterGridOptions = {}) {
  const { width: windowWidth } = useWindowDimensions();
  const insets = useSafeAreaInsets();
  const [measured, setMeasured] = useState<{ windowWidth: number; width: number } | null>(null);
  const onLayout = useCallback(
    (e: LayoutChangeEvent) => {
      const { width } = e.nativeEvent.layout;
      setMeasured((prev) => (prev?.width === width && prev.windowWidth === windowWidth ? prev : { windowWidth, width }));
    },
    [windowWidth],
  );

  const sides = 2 * (margin - spacing);
  const reserved = windowWidth - insets.left - insets.right - (rail ? RAIL_WIDTH : 0);
  const { columns, itemWidth } = posterGrid(reserved - sides, spacing, phoneColumns);
  // A width measured before the rotation says nothing about the new window.
  const box = measured?.windowWidth === windowWidth ? measured.width - insets.right - (rail ? 0 : insets.left) : reserved;
  const gap = Math.max(spacing, (box - sides - columns * itemWidth) / (columns + 1));
  return {
    columns,
    itemWidth,
    // marginLeft of every cell.
    gap,
    // paddingLeft / paddingRight of the list content.
    paddingLeft: margin - spacing + (rail ? 0 : insets.left),
    paddingRight: margin - spacing + insets.right,
    onLayout,
  };
}
