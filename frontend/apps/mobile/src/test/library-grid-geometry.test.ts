import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// The library grid declares its row height to FlatList through getItemLayout,
// and FlatList TRUSTS it: with getItemLayout supplied it never measures a row.
// So every constant that feeds ROW_HEIGHT has to describe what is actually
// drawn, and the cell has to be unable to grow past it.
//
// Two ways that broke at once, both live in production:
//
//   - POSTER_HEIGHT was ITEM_WIDTH * 1.5, but MediaCard carries a marginRight
//     of SPACING on its own box, so the poster it draws is (ITEM_WIDTH -
//     SPACING) wide. The declared row was ~12px taller than any real row;
//   - the technical badges (rating, resolution, HDR) were positioned `bottom: 6`
//     of the CELL - poster plus title plus year - so the quality chip rendered
//     under the artwork, in the gap before the next row. "La qualité est entre 2
//     vignettes."
//
// The badges have since moved into MediaCard itself, inside the poster box,
// so every poster of the app carries them (the home rows and the media pages
// had none): the grid must not draw a second set of its own.
//
// Read as source rather than rendered: these are layout constants and an
// absolute-position anchor, and a jsdom FlatList measures nothing.

const LIBRARY = join(__dirname, "..", "..", "app", "(auth)", "library", "[libraryId].tsx");
const CARD = join(__dirname, "..", "components", "MediaCard.tsx");

function source(): string {
  return readFileSync(LIBRARY, "utf8");
}

describe("library grid geometry", () => {
  it("derives the poster height from the width MediaCard actually receives", () => {
    const src = source();
    expect(
      src,
      "MediaCard reserves SPACING for its own marginRight, so a poster derived from ITEM_WIDTH " +
        "describes one nobody draws - and every row height built on it is wrong",
    ).toMatch(/const CARD_WIDTH = ITEM_WIDTH - SPACING;/);
    expect(src).toMatch(/const POSTER_HEIGHT = CARD_WIDTH \* 1\.5;/);
  });

  it("passes that same width to the card", () => {
    expect(source()).toMatch(/width=\{CARD_WIDTH\}/);
  });

  it("builds the row height from the pinned parts, never from a guessed constant", () => {
    const src = source();
    expect(src).toMatch(/const ROW_HEIGHT = POSTER_HEIGHT \+ META_HEIGHT \+ SPACING;/);
    expect(
      src,
      "ROW_HEIGHT + '30' was a guess at the title block; a cell that renders taller than the " +
        "number handed to getItemLayout drifts a few pixels per row, forever",
    ).not.toMatch(/ROW_HEIGHT = POSTER_HEIGHT \+ 30/);
  });

  // The caption height must come from the component that DRAWS the caption.
  // Guessed at 34 here, it was two pixels short of the two lines MediaCard
  // renders, and the cell's own clip sliced the year in half - a fix that
  // introduced a defect of its own (emulator).
  it("takes the caption's parts from MediaCard instead of guessing them", () => {
    const src = source();
    expect(src).toMatch(/import \{ MediaCard, CARD_TEXT_GAP, CARD_LINE_HEIGHT \}/);
  });

  // A phone on a larger text setting scales the caption's lineHeight with its
  // font: a cell sized at scale 1 clipped the year, then the title.
  it("grows the caption height with the system font scale", () => {
    expect(source()).toMatch(/const META_HEIGHT = Math\.ceil\(CARD_TEXT_GAP \+ CARD_LINE_HEIGHT \* 2 \* PixelRatio\.getFontScale\(\)\);/);
  });

  // Edge to edge, the navigation bar covers the bottom of the screen.
  it("ends the grid above the system navigation bar", () => {
    expect(source()).toMatch(/contentContainerStyle=\{\{ paddingTop: SPACING, paddingBottom: insets\.bottom \+ SPACING \}\}/);
  });

  it("pins the caption line height in MediaCard, so the total is arithmetic", () => {
    const card = readFileSync(
      join(__dirname, "..", "components", "MediaCard.tsx"),
      "utf8",
    );
    expect(
      card,
      "left to the platform's default leading, two 13px lines are not a number this grid can rely on",
    ).toMatch(/export const CARD_CAPTION_HEIGHT = CARD_TEXT_GAP \+ CARD_LINE_HEIGHT \* 2;/);
    // Both lines must actually use it, or the constant describes nothing.
    expect(card.match(/lineHeight: CARD_LINE_HEIGHT/g) ?? []).toHaveLength(2);
  });

  it("clips the cell to the height it promised, so a long title cannot stretch a row", () => {
    expect(source()).toMatch(/height: POSTER_HEIGHT \+ META_HEIGHT, overflow: "hidden"/);
  });

  it("anchors the badges to the poster, not to the cell", () => {
    const card = readFileSync(CARD, "utf8");
    expect(
      card,
      "the badges must live inside the poster box; anchored to the cell they land " +
        "below the artwork, between two thumbnails",
    ).toMatch(/height: cardHeight,[\s\S]*<PosterBadges[\s\S]*<\/View>\s*<Text/);
    expect(source(), "the grid draws no second set of badges over MediaCard's").not.toMatch(/techBadge|resolutionLabel\(/);
  });
});
