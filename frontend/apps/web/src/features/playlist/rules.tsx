import { useCallback, type SelectHTMLAttributes } from "react";
import { useTranslation } from "react-i18next";
import { useLibraryServiceListLibraries } from "@evey/api";
import { mediaTypeLabelKey } from "@evey/client";

// What the rules of a smart playlist and of a smart collection share.

export const RULE_FIELD_KEYS: Record<string, string> = {
  genre: "media.playlist.fieldGenre",
  year: "media.playlist.fieldYear",
  type: "media.playlist.fieldType",
  rating_gte: "media.playlist.fieldRating",
  library_id: "media.playlist.fieldLibrary",
  title: "media.library.titleSort",
};

export const RULE_MEDIA_TYPES = [
  "MEDIA_ITEM_TYPE_MOVIE",
  "MEDIA_ITEM_TYPE_SERIES",
  "MEDIA_ITEM_TYPE_EPISODE",
  "MEDIA_ITEM_TYPE_ALBUM",
  "MEDIA_ITEM_TYPE_ARTIST",
  "MEDIA_ITEM_TYPE_TRACK",
];

const OPERATORS: Record<string, string> = { eq: "=", gte: ">=", lte: "<=", gt: ">", lt: "<" };

/** Reads a rule as a person would: "Library = Films", never its stored ids. */
export function useRuleText() {
  const { t } = useTranslation();
  const { data } = useLibraryServiceListLibraries();
  const libraries = data?.libraries;
  return useCallback(
    (rule: { field: string; operator: string; value: string }) => {
      const labelKey = RULE_FIELD_KEYS[rule.field];
      const typeKey = rule.field === "type" ? mediaTypeLabelKey(rule.value) : null;
      const value = typeKey
        ? t(typeKey)
        : rule.field === "library_id"
          ? libraries?.find((l) => l.id === rule.value)?.name ?? rule.value
          : rule.value;
      // The rating label carries its own sign.
      const operator = rule.field === "rating_gte" ? "" : OPERATORS[rule.operator] ?? ":";
      return [labelKey ? t(labelKey) : rule.field, operator, value].filter(Boolean).join(" ");
    },
    [t, libraries],
  );
}

type LibraryRuleSelectProps = Omit<SelectHTMLAttributes<HTMLSelectElement>, "onChange"> & {
  value: string;
  onChange: (value: string) => void;
};

/** A library rule stores the library's id: picked by name, never typed. */
export function LibraryRuleSelect({ value, onChange, ...props }: LibraryRuleSelectProps) {
  const { t } = useTranslation();
  const { data } = useLibraryServiceListLibraries();
  const libraries = data?.libraries ?? [];
  return (
    <select {...props} value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="" disabled>{t("media.library.selectLibrary")}</option>
      {value && !libraries.some((l) => l.id === value) && <option value={value}>{value}</option>}
      {libraries.map((l) => (
        <option key={l.id} value={l.id}>{l.name}</option>
      ))}
    </select>
  );
}
