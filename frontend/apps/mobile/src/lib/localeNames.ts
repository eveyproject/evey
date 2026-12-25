import table from "./localeNames.json";

type Kind = "regions" | "languages";
type Names = [code: string, name: string][];

const TABLE = table as unknown as Record<string, Record<Kind, Names>>;

// Hermes has no Intl.DisplayNames: the CLDR names are embedded for the app's
// languages, each list already in that language's alphabetical order.
export function localeNames(kind: Kind, locale: string): Names {
  return (TABLE[locale.split("-")[0]] ?? TABLE.en)[kind];
}
