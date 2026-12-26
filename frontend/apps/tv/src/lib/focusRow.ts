// A focused card grows past its box (FocusableCard) and a horizontal list clips
// at its own edges: without room, the ring lost its top and bottom. The list
// takes that room from around it and gives it back as padding, so nothing on
// the screen moves.
export const FOCUS_ROW_ROOM = 12;

/** On a horizontal list whose content starts at its left edge. */
export const FOCUS_ROW = { marginVertical: -FOCUS_ROW_ROOM, marginLeft: -FOCUS_ROW_ROOM } as const;
export const FOCUS_ROW_CONTENT = { padding: FOCUS_ROW_ROOM } as const;

/** On one whose content already has a wider side padding of its own. */
export const FOCUS_ROW_PADDED = { marginVertical: -FOCUS_ROW_ROOM } as const;
export const focusRowPaddedContent = (paddingHorizontal: number) => ({ paddingVertical: FOCUS_ROW_ROOM, paddingHorizontal });
