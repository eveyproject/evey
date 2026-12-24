import i18n from "i18next";

export function typeLabel(t?: string): string {
  if (t === "MEDIA_ITEM_TYPE_MOVIE") return i18n.t("media.itemType.movie");
  if (t === "MEDIA_ITEM_TYPE_SERIES") return i18n.t("media.itemType.series");
  return "";
}
