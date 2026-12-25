import { afterEach, describe, expect, it, vi } from "vitest";
import { localeNames } from "./localeNames";

const LOCALES = ["en", "fr", "de", "es", "hi", "zh"];

afterEach(() => vi.unstubAllGlobals());

describe("localeNames", () => {
  it("names countries and languages without Intl.DisplayNames", () => {
    vi.stubGlobal("Intl", {});
    expect(new Map(localeNames("regions", "fr")).get("DE")).toBe("Allemagne");
    expect(new Map(localeNames("languages", "fr")).get("de")).toBe("Allemand");
    expect(new Map(localeNames("regions", "en-US")).get("DE")).toBe("Germany");
    expect(new Map(localeNames("regions", "xx")).get("DE")).toBe("Germany");
  });

  it("offers the same codes in every language, none left as a bare code", () => {
    for (const kind of ["regions", "languages"] as const) {
      const codes = localeNames(kind, "en").map(([c]) => c).sort();
      for (const locale of LOCALES) {
        const names = localeNames(kind, locale);
        expect(names.map(([c]) => c).sort()).toEqual(codes);
        expect(names.filter(([c, n]) => !n || n === c)).toEqual([]);
      }
    }
  });
});
