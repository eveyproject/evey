import { memo } from "react";
import { Text, Pressable, StyleSheet, Linking } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import type { V1Trailer } from "@evey/api";
import { trailerUrl } from "@evey/client";
import { useTheme } from "../../providers/ThemeProvider";

export const TrailerButton = memo(function TrailerButton({ trailer }: { trailer: V1Trailer }) {
  const { t } = useTranslation();
  const theme = useTheme();

  const url = trailerUrl(trailer);

  if (!url) return null;

  return (
    <Pressable
      onPress={() => Linking.openURL(url)}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 6,
        paddingHorizontal: 12,
        paddingVertical: 8,
        borderRadius: theme.radii.sm,
        backgroundColor: theme.colors.surface,
        borderWidth: StyleSheet.hairlineWidth,
        borderColor: theme.colors.border,
      }}
      accessible={true}
      accessibilityLabel={t("media.detail.trailer")}
      accessibilityRole="link"
    >
      <Ionicons name="play" size={14} color={theme.colors.text} />
      <Text style={{ color: theme.colors.text, fontSize: 13, fontWeight: "500" }}>
        {t("media.detail.trailer")}
      </Text>
    </Pressable>
  );
});
