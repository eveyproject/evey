import { useCallback, useEffect } from "react";
import { View, Text, StyleSheet } from "react-native";
import { useTranslation } from "react-i18next";
import { episodeLabel as sharedEpisodeLabel, type V1MediaItem } from "@evey/api";
import { useTheme } from "../providers/ThemeProvider";
import { FocusableCard } from "./FocusableCard";
import { FONT_SIZE } from "@evey/theme";

interface NextEpisodeOverlayProps {
  visible: boolean;
  ended: boolean;
  countdown: number;
  /** Past the "still watching?" threshold: the card waits for the viewer. */
  stillWatching?: boolean;
  nextEpisode: V1MediaItem | null | undefined;
  onPlayNow: () => void;
  onCancel: () => void;
  /** Reports whether one of the card's two buttons holds the remote. */
  onFocusChange?: (focused: boolean) => void;
  /** Bumped by the player to put the remote back on "Play now". */
  focusRequest?: number;
}

export function NextEpisodeOverlay({ visible, ended, countdown, stillWatching = false, nextEpisode, onPlayNow, onCancel, onFocusChange, focusRequest }: NextEpisodeOverlayProps) {
  const { t } = useTranslation();
  const theme = useTheme();
  const show = visible && !!nextEpisode;
  // The card can vanish under the remote (played, cancelled, timed out)
  // without its buttons blurring first.
  useEffect(() => {
    if (!show) onFocusChange?.(false);
    return () => onFocusChange?.(false);
  }, [show, onFocusChange]);
  const focusIn = useCallback(() => onFocusChange?.(true), [onFocusChange]);
  const focusOut = useCallback(() => onFocusChange?.(false), [onFocusChange]);

  if (!visible || !nextEpisode) return null;

  // The series is obvious while its next episode is announced: code and title.
  const episodeLine =
    nextEpisode.indexNumber != null
      ? sharedEpisodeLabel({
          seasonNumber: nextEpisode.seasonIndexNumber,
          episodeNumber: nextEpisode.indexNumber,
          title: nextEpisode.title,
        }) || t("player.nextEpisodeOverlay.episode", { number: nextEpisode.indexNumber })
      : [t("player.nextEpisodeOverlay.nextEpisode", "Next episode"), nextEpisode.title].filter(Boolean).join(" · ");

  return (
    <View style={[styles.container, { backgroundColor: theme.colors.surface, borderColor: theme.colors.border }]}>
      <Text style={[styles.heading, { color: theme.colors.textMuted }]}>
        {stillWatching
          ? t("player.nextEpisodeOverlay.stillWatching", "Still watching?")
          : ended
            ? t("player.nextEpisodeOverlay.nextIn", { seconds: Math.max(countdown, 0) })
            : t("player.nextEpisodeOverlay.upNext", "Up next")}
      </Text>
      {episodeLine ? (
        <Text style={[styles.title, { color: theme.colors.text }]} numberOfLines={1}>
          {episodeLine}
        </Text>
      ) : null}
      <View style={styles.actions}>
        <FocusableCard
          hasTVPreferredFocus={true}
          focusRequest={focusRequest}
          onFocus={focusIn}
          onBlur={focusOut}
          onPress={onPlayNow}
          accessibilityLabel={t("player.nextEpisodeOverlay.playNow", "Play now")}
          style={[styles.button, { backgroundColor: theme.colors.accent }]}
        >
          <Text style={[styles.playText, { color: theme.colors.onAccent }]}>{t("player.nextEpisodeOverlay.playNow", "Play now")}</Text>
        </FocusableCard>
        <FocusableCard
          onFocus={focusIn}
          onBlur={focusOut}
          onPress={onCancel}
          accessibilityLabel={t("common.cancel", "Cancel")}
          style={[styles.button, { backgroundColor: theme.colors.bg }]}
        >
          <Text style={[styles.cancelText, { color: theme.colors.text }]}>{t("common.cancel", "Cancel")}</Text>
        </FocusableCard>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    position: "absolute",
    bottom: 60,
    right: 40,
    width: 420,
    borderRadius: 16,
    borderWidth: 1,
    padding: 24,
  },
  heading: {
    fontSize: FONT_SIZE.sm,
    fontWeight: "600",
    textTransform: "uppercase",
    letterSpacing: 1,
  },
  title: {
    fontSize: FONT_SIZE.xl,
    fontWeight: "700",
    marginTop: 4,
    marginBottom: 16,
  },
  actions: {
    flexDirection: "row",
    gap: 10,
  },
  button: {
    flex: 1,
    paddingHorizontal: 12,
    paddingVertical: 9,
    alignItems: "center",
    justifyContent: "center",
  },
  playText: {
    fontWeight: "700",
    fontSize: FONT_SIZE.base,
  },
  cancelText: {
    fontWeight: "600",
    fontSize: FONT_SIZE.base,
  },
});
