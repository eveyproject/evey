import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { FOCUS_ROW, FOCUS_ROW_CONTENT, FOCUS_ROW_PADDED, focusRowPaddedContent } from "./focusRow";

const ROOT = path.resolve(__dirname, "../..");

function sources(dir: string): string[] {
  return readdirSync(path.join(ROOT, dir), { withFileTypes: true }).flatMap((e) => {
    const rel = path.join(dir, e.name);
    if (e.isDirectory()) return sources(rel);
    return e.name.endsWith(".tsx") && !e.name.endsWith(".test.tsx") ? [rel] : [];
  });
}

describe("focusRow", () => {
  it("gives back as padding exactly what it takes around the list", () => {
    expect(FOCUS_ROW_CONTENT.padding).toBe(-FOCUS_ROW.marginVertical);
    expect(FOCUS_ROW_CONTENT.padding).toBe(-FOCUS_ROW.marginLeft);
    expect(focusRowPaddedContent(24)).toEqual({ paddingVertical: -FOCUS_ROW_PADDED.marginVertical, paddingHorizontal: 24 });
  });

  // A list added without the room cuts the ring of the card the remote is on.
  it("is used by every horizontal list of the app", () => {
    for (const file of ["app", "src"].flatMap(sources)) {
      const text = readFileSync(path.join(ROOT, file), "utf8");
      const lists = (text.match(/<(?:TV)?(?:FlatList|ScrollView)\s+horizontal\b/g) ?? []).length;
      const roomy = (text.match(/style=\{(?:FOCUS_ROW|FOCUS_ROW_PADDED|styles\.focusRow)\}/g) ?? []).length;
      expect(roomy, file).toBe(lists);
    }
  });
});
