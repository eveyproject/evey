// Where a scrolling screen must stand for the focused element to show whole,
// with room around it. The platform's own scroll-to-focus brings an element
// flush with the edge of its list, and leaves it cut when the focus arrives
// on a card only part of which was on screen: its ring, its zoom and its
// label were then under the screen's edge.

/** Room kept between the focused element and the edges of what scrolls it. */
export const FOCUS_REVEAL_MARGIN = 40;

export interface FocusRevealInput {
  /** The element's start and size along the scroll axis, in the content's coordinates. */
  itemStart: number;
  itemSize: number;
  /** Where the scroller stands, and how much of the content it shows. */
  offset: number;
  viewportSize: number;
  /** The content's whole size; 0 when not known yet. */
  contentSize: number;
  margin: number;
}

/** The offset that shows the element whole, or null when it already does. */
export function focusRevealOffset(input: FocusRevealInput): number | null {
  const { itemStart, itemSize, offset, viewportSize, contentSize } = input;
  if (viewportSize <= 0) return null;
  // An element nearly as tall as the screen gets what room is left, shared.
  const margin = Math.max(0, Math.min(input.margin, (viewportSize - itemSize) / 2));
  const maxOffset = contentSize > 0 ? Math.max(0, contentSize - viewportSize) : Number.POSITIVE_INFINITY;
  let target = offset;
  if (itemStart + itemSize + margin > offset + viewportSize) target = itemStart + itemSize + margin - viewportSize;
  // The start wins over the end: an element taller than the screen shows its top.
  if (itemStart - margin < target) target = itemStart - margin;
  // An element of the first screen shows with what is above it (the page's
  // title, a list's filters): coming back up never leaves them half scrolled.
  // Half the room is enough there: an element that keeps exactly its room at
  // the top of the page missed the rule by a fraction of a point.
  if (itemStart + itemSize + margin / 2 <= viewportSize) target = 0;
  target = Math.round(Math.max(0, Math.min(maxOffset, target)));
  return Math.abs(target - offset) < 1 ? null : target;
}
