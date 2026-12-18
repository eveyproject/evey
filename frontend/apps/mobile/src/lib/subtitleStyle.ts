// Shared implementation lives in @evey/client (packages/client/src/native/subtitleStyle.ts).
// This module keeps the path the screens and their tests import.
import { Platform } from "react-native";
import * as SecureStore from "expo-secure-store";

export { DEFAULT_SUBTITLE_STYLE, SUBTITLE_TEXT_COLORS, SUBTITLE_BG_COLORS, subtitleCueFontSizePx, subtitleBgRgba, getSubtitleStylePref, saveSubtitleStylePref } from "@evey/client/native/subtitleStyle";
export type { SubtitleStyle, SubtitleBgSwatch } from "@evey/client/native/subtitleStyle";

// The typeface is this device's choice, not the profile's: the families a
// phone ships are not a browser's, so the web keeps its own the same way.
export type SubtitleFont = "" | "sans-serif" | "serif" | "monospace";

export const SUBTITLE_FONTS: { labelKey: string; value: SubtitleFont }[] = [
  { labelKey: "player.fonts.default", value: "" },
  { labelKey: "player.fonts.sansSerif", value: "sans-serif" },
  { labelKey: "player.fonts.serif", value: "serif" },
  { labelKey: "player.fonts.monospace", value: "monospace" },
];

// Android resolves the generic names itself; iOS needs a family it ships.
const IOS_FONTS: Record<Exclude<SubtitleFont, "">, string> = {
  "sans-serif": "Helvetica",
  serif: "Georgia",
  monospace: "Courier",
};

/** The fontFamily to hand a Text, or undefined for the system default. */
export function nativeSubtitleFontFamily(font: SubtitleFont): string | undefined {
  if (!font) return undefined;
  return Platform.OS === "ios" ? IOS_FONTS[font] : font;
}

function isSubtitleFont(v: unknown): v is SubtitleFont {
  return SUBTITLE_FONTS.some((f) => f.value === v);
}

const FONT_KEY = "evey-subtitle-font";

export async function getSubtitleFontPref(): Promise<SubtitleFont> {
  try {
    const raw = await SecureStore.getItemAsync(FONT_KEY);
    return isSubtitleFont(raw) ? raw : "";
  } catch {
    return "";
  }
}

export async function saveSubtitleFontPref(font: SubtitleFont): Promise<void> {
  try {
    await SecureStore.setItemAsync(FONT_KEY, font);
  } catch {
    /* no keystore available: the choice just won't stick */
  }
}

// Cue text scales with the picture, not the screen: in portrait the window is
// far taller than the video, and sizing from its height drew lines several
// times too large. A 16:9 frame fitted to the window is the reference.
export function subtitleReferenceHeight(windowWidth: number, windowHeight: number): number {
  return Math.min(windowHeight, (windowWidth * 9) / 16);
}

/** Whether a background swatch is the one in use: "none" is opacity 0, the others need some. */
export function isBgSwatchSelected(swatch: { value: string; opacity?: number }, bgColor: string, bgOpacity: number): boolean {
  return swatch.opacity === 0 ? bgOpacity === 0 : bgOpacity > 0 && bgColor === swatch.value;
}

/** The patch a background swatch applies: a colour picked after "none" comes back visible. */
export function bgSwatchPatch(swatch: { value: string; opacity?: number }, bgOpacity: number): { bgColor: string; bgOpacity: number } {
  if (swatch.opacity !== undefined) return { bgColor: swatch.value, bgOpacity: swatch.opacity };
  return { bgColor: swatch.value, bgOpacity: bgOpacity || 75 };
}
