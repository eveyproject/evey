import i18n from "i18next";
import { afterEach, expect, it } from "vitest";
import { oneDecimal } from "./uiLocale";

const before = i18n.language;
afterEach(() => { void i18n.changeLanguage(before); });

it("writes a rating the way the picked language does", async () => {
  await i18n.changeLanguage("fr");
  expect(oneDecimal(7.5)).toBe("7,5");
  expect(oneDecimal(8)).toBe("8,0");
  await i18n.changeLanguage("en");
  expect(oneDecimal(7.5)).toBe("7.5");
});
