import { describe, it, expect } from "vitest";
import { regionOptions } from "./regionList";

describe("regionOptions", () => {
  it("names the countries in the asked language, sorted by name", () => {
    const fr = regionOptions("fr");
    expect(fr.find((o) => o.value === "DE")?.label).toBe("Allemagne");
    expect(regionOptions("en").find((o) => o.value === "DE")?.label).toBe("Germany");
    const labels = fr.map((o) => o.label);
    expect(labels).toEqual([...labels].sort((a, b) => a.localeCompare(b, "fr")));
  });

  it("falls back to the codes on an unusable locale", () => {
    expect(regionOptions("not a locale").find((o) => o.value === "FR")?.label).toBe("FR");
  });
});
