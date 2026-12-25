import { memo } from "react";
import { Text, Pressable, StyleSheet, Linking } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import type { V1Trailer } from "@evey/api";
import { trailerUrl } from "@evey/client";
import { useTheme } from "../../providers/ThemeProvider";

export const TrailerButton = memo(function TrailerButton({ trailer, position }: { trailer: V1Trailer; position?: number }) {
  const { t } = useTranslation();
  const theme = useTheme();

  const url = trailerUrl(trailer);

  if (!url) return null;

  const label = position ? `${t("media.detail.trailer")} ${position}` : t("media.detail.trailer");

  return (
    <Pressable
      onPress={() => Linking.openURL(url)}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 6,
        paddingHorizontal: 12,
        paddingVertical: 10,
        borderRadius: theme.radii.sm,
        backgroundColor: theme.colors.surface,
        borderWidth: StyleSheet.hairlineWidth,
        borderColor: theme.colors.border,
      }}
      accessible={true}
      accessibilityLabel={label}
      accessibilityRole="link"
    >
      <Ionicons name="play" size={14} color={theme.colors.text} />
      <Text style={{ color: theme.colors.text, fontSize: 13, fontWeight: "500" }}>
        {label}
      </Text>
    </Pressable>
  );
});
