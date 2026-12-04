// A television browser can leave its pointer parked over the page while the
// viewer drives everything with the arrows. A key press hides it; a pointer
// that really moves (LG's Magic Remote, a mouse) brings it back.
export const POINTER_HIDDEN_CLASS = "tv-pointer-hidden";

// Some engines fire a mousemove with no movement when the page scrolls or a
// layer moves under a parked pointer: only a real displacement counts.
const MIN_MOVE_PX = 3;

let installed = false;

// What the page actually receives, for the diagnostic beacon: a browser in
// pointer mode turns the arrows into pointer moves and the page sees no
// arrow key at all.
const ARROWS = new Set(["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Left", "Right", "Up", "Down"]);
const ARROW_CODES = new Set([37, 38, 39, 40]);
let arrowKeys = 0;
let otherKeys = 0;
let pointerMoves = 0;

/** "input=arrows:N,keys:N,moves:N" since the page loaded. */
export function describeInput(): string {
  return `input=arrows:${arrowKeys},keys:${otherKeys},moves:${pointerMoves}`;
}

export function initPointerHiding(root: HTMLElement = document.documentElement, target: Window = window): () => void {
  if (installed) return () => {};
  installed = true;
  let lastX: number | null = null;
  let lastY: number | null = null;

  const onKey = (e: KeyboardEvent) => {
    if (ARROWS.has(e.key) || ARROW_CODES.has(e.keyCode)) arrowKeys++;
    else otherKeys++;
    root.classList.add(POINTER_HIDDEN_CLASS);
  };
  const onMove = (e: MouseEvent) => {
    const moved = lastX === null || lastY === null
      ? false
      : Math.abs(e.clientX - lastX) + Math.abs(e.clientY - lastY) >= MIN_MOVE_PX;
    lastX = e.clientX;
    lastY = e.clientY;
    if (moved) {
      pointerMoves++;
      root.classList.remove(POINTER_HIDDEN_CLASS);
    }
  };

  // Hidden from the start: a television page opens with no pointer in use.
  root.classList.add(POINTER_HIDDEN_CLASS);
  target.addEventListener("keydown", onKey, true);
  target.addEventListener("mousemove", onMove, { passive: true });
  return () => {
    installed = false;
    arrowKeys = 0;
    otherKeys = 0;
    pointerMoves = 0;
    target.removeEventListener("keydown", onKey, true);
    target.removeEventListener("mousemove", onMove);
    root.classList.remove(POINTER_HIDDEN_CLASS);
  };
}
