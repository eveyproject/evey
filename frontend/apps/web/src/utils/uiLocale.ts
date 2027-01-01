import i18n from "i18next";

// The language picked in Evey, for dates and numbers: without it they follow
// the browser, English months in a French page.
export const uiLocale = (): string | undefined => i18n.language || undefined;

/** A rating with its one decimal: 7.5, or 7,5 where a comma separates. */
export const oneDecimal = (value: number): string =>
  value.toLocaleString(uiLocale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 });
