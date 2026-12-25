// Adding to an empty queue starts the music, and the bar that appears claims
// the remote, as it does when a track is played. After a "+" that would pull
// the viewer out of the list they are still picking from: the add says so
// here, and the bar leaves the focus where it is, once.
let keepFocus = false;

export function keepFocusOnNextBar(): void {
  keepFocus = true;
}

/** Whether the bar about to appear may take the remote; resets the request. */
export function barMayTakeFocus(): boolean {
  const may = !keepFocus;
  keepFocus = false;
  return may;
}
