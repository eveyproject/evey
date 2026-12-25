import { ScrollView, Text, StyleSheet } from "react-native";
import { Stack } from "expo-router";
import { useTranslation } from "react-i18next";
import { useSubtitleStyleSetting } from "@evey/client";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { ScreenFrame } from "../../../src/components/ScreenFrame";
import { SubtitleStyleSection } from "../../../src/components/SubtitleStyleSection";

/**
 * The subtitle appearance on a screen of its own, one tap from the settings
 * tab: the same value the player's menu writes, saved on the profile.
 */
export default function SubtitleSettingsScreen() {
  const theme = useTheme();
  const { t } = useTranslation();
  const { style, update, ready } = useSubtitleStyleSetting();

  return (
    <ScreenFrame>
      <ScrollView
        style={{ flex: 1, backgroundColor: theme.colors.bg }}
        contentContainerStyle={{ paddingTop: theme.spacing.md, paddingBottom: 40 }}
      >
        <Stack.Screen
          options={{
            headerShown: true,
            title: t("auth.settings.playback.subtitleStyleTitle", "Subtitle appearance"),
            headerStyle: { backgroundColor: theme.colors.surface },
            headerTintColor: theme.colors.text,
          }}
        />
        <Text style={[styles.hint, { color: theme.colors.textMuted, marginHorizontal: theme.spacing.md }]}>
          {t("auth.settings.playback.subtitleStyleDesc", "How subtitles look on every device signed in to this profile.")}
        </Text>
        <SubtitleStyleSection style={style} onChange={update} disabled={!ready} />
      </ScrollView>
    </ScreenFrame>
  );
}

const styles = StyleSheet.create({
  hint: { fontSize: 13, lineHeight: 18, marginBottom: 12 },
});
