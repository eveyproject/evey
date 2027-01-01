// Bringing the focused element into view, with room around it.
//
// The browser's own "nearest" stops the moment the element's box touches the
// edge of its scroller: the focus ring, drawn outside that box, was cut, and a
// card's title under its poster with it. Here the element lands a margin away
// from the edge, on both axes, in every scroller that holds it.

/** How far from the edge of its scroller a focused element comes to rest, in rem (10 dp each). */
export const REVEAL_MARGIN_REM = 4;

/**
 * How far one axis has to scroll for [start, end] to sit inside
 * [viewStart, viewEnd] with the margin. Zero when it already does.
 */
export function revealDelta(start: number, end: number, viewStart: number, viewEnd: number, margin: number): number {
  const room = viewEnd - viewStart - (end - start);
  if (room <= 0) return start - viewStart;
  // An element as large as its scroller keeps what margin there is.
  const kept = Math.max(0, Math.min(margin, room / 2));
  if (start < viewStart + kept) return start - (viewStart + kept);
  if (end > viewEnd - kept) return end - (viewEnd - kept);
  return 0;
}

/** Where the element sits in its scroller's content, and what the scroller can show. */
export interface RevealAxis {
  scroll: number;
  /** The furthest the scroller goes. */
  scrollMax: number;
  contentStart: number;
  contentEnd: number;
  viewSize: number;
}

/**
 * The scroll position that shows the element: the one the delta gives, or the
 * very start when the element belongs to the first screen, so a page's title
 * and a row's first cards are not left half scrolled away - and the very end
 * for an element of the last screen, so what follows the last thing the remote
 * can reach (a closing paragraph, the end of a row) is shown too.
 */
export function revealTarget(axis: RevealAxis, delta: number, margin: number): number {
  const kept = Math.min(margin, axis.viewSize / 4);
  if (axis.contentEnd + kept <= axis.viewSize) return 0;
  if (axis.contentStart - kept >= axis.scrollMax && axis.contentEnd - axis.scrollMax + kept <= axis.viewSize) return axis.scrollMax;
  return Math.max(0, Math.min(axis.scrollMax, axis.scroll + delta));
}

/**
 * Where a scroller's visible area ends once the floating home button is
 * counted: the button sits over the bottom of the page, and a row brought
 * "into view" behind it had its first card's title under the button.
 */
function clearOfHomeButton(viewTop: number, viewBottom: number, margin: number): number {
  const button = document.querySelector(".home-shortcut")?.getBoundingClientRect();
  if (!button || button.height === 0 || button.top <= viewTop || button.top >= viewBottom) return viewBottom;
  // A quarter of the margin: the focused card has not grown yet when it is measured.
  return Math.min(viewBottom, button.top - margin / 4 + margin);
}

/**
 * Moves a scroller, and says how much of the move is still to come. A smooth
 * scroller animates, and a second key press found the first move unfinished:
 * a held key walked the focus far ahead of the page. So an element with
 * nothing of it in view is jumped to, and only a short move is animated.
 */
function scrollTo(parent: HTMLElement, axis: "scrollTop" | "scrollLeft", target: number, jump: boolean): number {
  const before = parent[axis];
  if (jump) {
    const kept = parent.style.scrollBehavior;
    parent.style.scrollBehavior = "auto";
    parent[axis] = target;
    parent.style.scrollBehavior = kept;
  } else {
    parent[axis] = target;
  }
  return target - before - (parent[axis] - before);
}

function scrolls(overflow: string): boolean {
  return overflow === "auto" || overflow === "scroll";
}

/** Scrolls every scroller around the node so that it shows whole, margin included. */
export function revealNode(node: HTMLElement | null | undefined): void {
  if (!node || typeof node.getBoundingClientRect !== "function") return;
  const margin = REVEAL_MARGIN_REM * (parseFloat(getComputedStyle(document.documentElement).fontSize) || 16);
  // What the scrollers already crossed is taken off the node's box as the walk
  // goes up: a smooth scroll has not moved anything yet when the next one is read.
  let shiftX = 0;
  let shiftY = 0;
  for (let parent = node.parentElement; parent; parent = parent.parentElement) {
    const style = getComputedStyle(parent);
    const alongY = scrolls(style.overflowY) && parent.scrollHeight > parent.clientHeight + 1;
    const alongX = scrolls(style.overflowX) && parent.scrollWidth > parent.clientWidth + 1;
    if (!alongX && !alongY) continue;
    const box = node.getBoundingClientRect();
    const view = parent.getBoundingClientRect();
    if (alongY) {
      const top = box.top - shiftY;
      const bottom = box.bottom - shiftY;
      const viewTop = view.top + parent.clientTop;
      const viewBottom = node.closest(".home-shortcut") ? viewTop + parent.clientHeight : clearOfHomeButton(viewTop, viewTop + parent.clientHeight, margin);
      const delta = revealDelta(top, bottom, viewTop, viewBottom, margin);
      const target = revealTarget({
        scroll: parent.scrollTop,
        scrollMax: parent.scrollHeight - parent.clientHeight,
        contentStart: top - viewTop + parent.scrollTop,
        contentEnd: bottom - viewTop + parent.scrollTop,
        viewSize: viewBottom - viewTop,
      }, delta, margin);
      if (target !== parent.scrollTop) shiftY += scrollTo(parent, "scrollTop", target, bottom <= viewTop || top >= viewBottom);
    }
    if (alongX) {
      const left = box.left - shiftX;
      const right = box.right - shiftX;
      const viewLeft = view.left + parent.clientLeft;
      const delta = revealDelta(left, right, viewLeft, viewLeft + parent.clientWidth, margin);
      const target = revealTarget({
        scroll: parent.scrollLeft,
        scrollMax: parent.scrollWidth - parent.clientWidth,
        contentStart: left - viewLeft + parent.scrollLeft,
        contentEnd: right - viewLeft + parent.scrollLeft,
        viewSize: parent.clientWidth,
      }, delta, margin);
      if (target !== parent.scrollLeft) shiftX += scrollTo(parent, "scrollLeft", target, right <= viewLeft || left >= viewLeft + parent.clientWidth);
    }
  }
}
