import { useWindowDimensions } from "react-native";

// A poster in a home row is a third of a phone's width. Proportional alone,
// a tablet drew 280-420 dp posters and showed two of them: past the widest
// phone the card keeps its phone size and the row shows more of them.
export const ROW_CARD_MAX_WIDTH = 160;

export function rowCardWidth(shortSide: number): number {
  return Math.min(shortSide * 0.35, ROW_CARD_MAX_WIDTH);
}

// From the short side of the window: a card keeps its size through a rotation.
export function useRowCardWidth(): number {
  const { width, height } = useWindowDimensions();
  return rowCardWidth(Math.min(width, height));
}
