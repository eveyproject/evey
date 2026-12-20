import { useCallback } from "react";
import { Pressable, StyleSheet, Text, View, useWindowDimensions } from "react-native";
import { router } from "expo-router";
import { useTranslation } from "react-i18next";
import { sduiAssetPath, slotHidesErrors, useSduiSurface } from "@evey/client";
import { SduiView, type SduiAsset, type SduiPressableProps } from "@evey/client/native/SduiView";
import { FONT_SIZE } from "@evey/theme";
import { useTheme } from "../../providers/ThemeProvider";
import { useServerUrl } from "../../hooks/useServerUrl";
import { useAuthHeaders } from "../../hooks/useAuthenticatedImage";
import { SduiVideo } from "./SduiVideo";
import { suggestedSlotHeight } from "../plugins/slotHeight";

// A plugin's server-driven UI surface on the phone: the document its backend
// answers, drawn with the app's own views. No WebView, no plugin script.

// The app route of a path a document may name. The paths are the web's;
// this app has the same screens under them, except the home, which is "/".
export function mobileSduiNavTarget(path: string): string {
  return path === "/home" || path.startsWith("/home/") ? "/" : path;
}

function SduiPressable({ kind, label, selected, disabled, onPress, children }: SduiPressableProps) {
  return (
    <Pressable
      testID={`sdui-press-${kind}`}
      accessibilityRole={kind === "button" ? "button" : kind === "option" ? "radio" : "link"}
      accessibilityLabel={label}
      accessibilityState={{ disabled, ...(kind === "option" ? { checked: selected === true } : {}) }}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => (pressed ? styles.pressed : null)}
    >
      {children}
    </Pressable>
  );
}

interface SduiSurfaceProps {
  pluginId: string;
  slot: string;
  context?: Record<string, unknown>;
}

export function SduiSurface({ pluginId, slot, context }: SduiSurfaceProps) {
  const theme = useTheme();
  const { t } = useTranslation();
  const { width: windowWidth } = useWindowDimensions();
  const serverUrl = useServerUrl();
  const authHeaders = useAuthHeaders();
  // A picture of the plugin: a file on the Evey server, fetched as the viewer.
  const resolveAsset = useCallback(
    (src: string, rev: string): SduiAsset => ({ uri: `${serverUrl}${sduiAssetPath(pluginId, src, rev)}`, headers: authHeaders }),
    [serverUrl, authHeaders, pluginId],
  );
  const { doc, isError, notice, busy, runAction, navigate } = useSduiSurface({
    pluginId,
    slot,
    context,
    surface: "mobile",
    onNavigate: (to) => router.push(mobileSduiNavTarget(to) as never),
  });

  if (isError) {
    if (slotHidesErrors(slot)) return null;
    return (
      <View style={styles.error} testID="sdui-surface-error">
        <Text style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.xs }}>{t("admin.plugin.frontLoadError")}</Text>
      </View>
    );
  }
  if (!doc || doc.nodes.length === 0) return null;
  return (
    <View style={styles.surface} testID="sdui-surface">
      <SduiView
        doc={doc}
        colors={theme.colors}
        fontSizes={{ body: FONT_SIZE.sm, small: FONT_SIZE.xs }}
        busy={busy}
        onNavigate={navigate}
        onAction={runAction}
        resolveAsset={resolveAsset}
        renderVideo={(props) => <SduiVideo {...props} />}
        frameHeight={suggestedSlotHeight(slot, windowWidth)}
        renderPressable={(props) => <SduiPressable {...props} />}
      />
      {/* The last document stays; one quiet line says what did not happen. */}
      {notice && (
        <Text testID="sdui-surface-notice" accessibilityLiveRegion="polite" style={[styles.notice, { color: theme.colors.textMuted, fontSize: FONT_SIZE.xs }]}>
          {t(notice === "action" ? "admin.plugin.sduiActionFailed" : "admin.plugin.sduiStale")}
        </Text>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  surface: { paddingHorizontal: 16, paddingVertical: 8 },
  error: { paddingVertical: 8, paddingHorizontal: 16 },
  notice: { paddingTop: 6 },
  pressed: { opacity: 0.6 },
});
