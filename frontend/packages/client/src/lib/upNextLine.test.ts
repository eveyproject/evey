import { describe, expect, it } from "vitest";
import { upNextLine } from "./upNextLine";

const t = (k: string) => k;
const film = { title: "A film", type: "MEDIA_ITEM_TYPE_MOVIE", indexNumber: 0 } as const;
const episode = { title: "Pilot", type: "MEDIA_ITEM_TYPE_EPISODE", indexNumber: 1, seasonIndexNumber: 2, seriesTitle: "A show" } as const;

describe("upNextLine", () => {
  it("names a film by its title and an episode with its show in a playlist", () => {
    expect(upNextLine(film, true, t)).toBe("A film");
    expect(upNextLine(episode, true, t)).toMatch(/^A show.*S02E01.*Pilot$/);
  });

  it("leaves the show out while its own next episode is announced", () => {
    const line = upNextLine(episode, false, t);
    expect(line).toMatch(/S02E01.*Pilot$/);
    expect(line).not.toContain("A show");
  });
});
