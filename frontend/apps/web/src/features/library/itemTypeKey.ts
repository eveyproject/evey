import { mediaTypeLabelKey } from "@evey/client";

/** The label of a title's type, sent as the enum or, by collections and playlists, as "movie". */
export function itemTypeKey(type?: string): string | null {
  if (!type) return null;
  return mediaTypeLabelKey(type.startsWith("MEDIA_ITEM_TYPE_") ? type : `MEDIA_ITEM_TYPE_${type.toUpperCase()}`);
}
