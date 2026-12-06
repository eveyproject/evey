import { describe, expect, it } from "vitest";
import { episodeFileRows } from "./episodeFiles";

describe("episodeFileRows", () => {
  it("names each file relative to the season's folder", () => {
    expect(
      episodeFileRows(
        [
          { id: "e1", indexNumber: 1, filePath: "/tv/Show/S01/Show.S01E01.mkv" },
          { id: "e2", indexNumber: 2, filePath: "/tv/Show/S01/disc 2/Show.S01E02.mkv" },
        ],
        "/tv/Show/S01",
      ),
    ).toEqual([
      { id: "e1", code: "E01", name: "Show.S01E01.mkv" },
      { id: "e2", code: "E02", name: "disc 2/Show.S01E02.mkv" },
    ]);
  });

  it("keeps the whole path of a file outside the folder, and of every file without one", () => {
    // A sibling folder that merely starts with the same name is not inside it.
    expect(episodeFileRows([{ id: "e1", indexNumber: 1, filePath: "/tv/Show/S01 extras/a.mkv" }], "/tv/Show/S01")[0]!.name)
      .toBe("/tv/Show/S01 extras/a.mkv");
    expect(episodeFileRows([{ id: "e1", indexNumber: 1, filePath: "/tv/a.mkv" }], "")[0]!.name).toBe("/tv/a.mkv");
  });

  it("leaves out an episode without a path and gives no code to one without a number", () => {
    expect(
      episodeFileRows([{ id: "e1", indexNumber: 1, filePath: "" }, { id: "e2", filePath: "/tv/S/x.mkv" }], "/tv/S"),
    ).toEqual([{ id: "e2", code: "", name: "x.mkv" }]);
  });
});
