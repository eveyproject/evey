import { localeNames } from "./localeNames";

export interface RegionOption {
  code: string;
  label: string;
}

/** Every ISO 3166 country, named and sorted in the given language. */
export function regionOptions(locale: string): RegionOption[] {
  return localeNames("regions", locale).map(([code, label]) => ({ code, label }));
}
