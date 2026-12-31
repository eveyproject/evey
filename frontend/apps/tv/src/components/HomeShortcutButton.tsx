import React, { useCallback, useRef } from "react";
import { View, StyleSheet, useTVEventHandler } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import { useTheme } from "../providers/ThemeProvider";
import { FocusableCard } from "./FocusableCard";
import { refocus, rememberedFocus, type Focusable } from "../lib/focusMemory";

// What a screen under this button must keep clear at its bottom edge: the
// button (56) plus its margin (24) plus a little air. It floats over the
// content, and without the inset it sat ON it - a covered title in the
// history, a covered poster on a media page, a covered genre in the stats
// (seen on the living-room box).
export const HOME_SHORTCUT_INSET = 88;

interface HomeShortcutButtonProps {
  onPress: () => void;
  // Extra distance from the bottom edge, for the music bar that floats there
  // while an album plays: the button rides above it instead of under it.
  bottomOffset?: number;
}

// Floating, always-focusable way back to Home from a deep screen (media/
// person/library detail, collections, playlists, settings sub-pages...)
// that renders full-screen with no sidebar. A corner overlay rather than a
// remote-key reinterpretation: it never competes with the plain Back key,
// which keeps popping the stack one level as every Android TV user expects.
//
// No hasTVPreferredFocus here - the screen underneath owns its own initial
// focus target, this button must never steal it.
export function HomeShortcutButton({ onPress, bottomOffset = 0 }: HomeShortcutButtonProps) {
  const theme = useTheme();
  const { t } = useTranslation();
  const focused = useRef(false);
  // Read on arrival: the platform's own move away from the button puts
  // another element in the memory before the key is heard here.
  const origin = useRef<Focusable | null>(null);
  const onFocus = useCallback(() => {
    focused.current = true;
    origin.current = rememberedFocus();
  }, []);
  const onBlur = useCallback(() => { focused.current = false; }, []);
  // UP and RIGHT go back to the element the viewer left for the button. The
  // page stands above it, not beside it: RIGHT found nothing, UP the nearest
  // row rather than the one left.
  useTVEventHandler((event) => {
    if (focused.current && (event.eventType === "right" || event.eventType === "up")) refocus(origin.current);
  });

  return (
    <View style={[styles.container, bottomOffset > 0 && { bottom: 24 + bottomOffset }]} pointerEvents="box-none">
      <FocusableCard
        onPress={onPress}
        accessibilityLabel={t("common.nav.home")}
        onFocus={onFocus}
        onBlur={onBlur}
        outsidePage
        style={[
          styles.button,
          { backgroundColor: theme.colors.surface, borderColor: theme.colors.border },
        ]}
      >
        <Ionicons name="home" size={28} color={theme.colors.accent} />
      </FocusableCard>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    position: "absolute",
    left: 24,
    bottom: 24,
    zIndex: 10,
  },
  button: {
    width: 56,
    height: 56,
    borderRadius: 28,
    borderWidth: 1,
    alignItems: "center",
    justifyContent: "center",
  },
});
