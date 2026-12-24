// The arithmetic of dragging a row of the queue screen, apart from the screen
// so it can be checked without a gesture.

export const QUEUE_ROW_HEIGHT = 60;

/** Where a row dragged by `dy` from `from` lands, among `count` rows. */
export function dragTargetIndex(from: number, dy: number, count: number): number {
  const to = from + Math.round(dy / QUEUE_ROW_HEIGHT);
  return Math.max(0, Math.min(count - 1, to));
}

/** How far a resting row steps aside for the one being dragged over it. */
export function dragShift(index: number, from: number, to: number): number {
  if (from < to && index > from && index <= to) return -QUEUE_ROW_HEIGHT;
  if (to < from && index >= to && index < from) return QUEUE_ROW_HEIGHT;
  return 0;
}
