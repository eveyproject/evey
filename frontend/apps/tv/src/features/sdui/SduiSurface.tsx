import { useCallback } from "react";
import { StyleSheet, Text, View, useWindowDimensions } from "react-native";
import { router } from "expo-router";
import { useTranslation } from "react-i18next";
import { isAllowedNavPath, sduiAssetPath, useSduiSurface } from "@evey/client";
import { SduiView, type SduiAsset, type SduiPressableProps } from "@evey/client/native/SduiView";
import { FONT_SIZE } from "@evey/theme";
import { useTheme } from "../../providers/ThemeProvider";
import { useServerUrl } from "../../hooks/useServerUrl";
import { useAuthHeaders } from "../../hooks/useAuthenticatedImage";
import { SduiVideo } from "./SduiVideo";
import { FocusableCard } from "../../components/FocusableCard";
import { HOME_CHROME_HEIGHT, HOME_ROW_FOOTPRINT } from "../../lib/tvLayout";

// A plugin's server-driven UI surface on the television: the document its
// backend answers, drawn with the app's own views. No WebView, so no focus
// to hand over: every link, navigable row and button is a focusable card of
// its own, which the D-pad reaches and leaves like any other card of the
// screen. A document with nothing to press holds no focus at all.

const ID = "[A-Za-z0-9_-]+";

// The screen of this app a document's path leads to, or null when the
// television has none under it: the press then does nothing, rather than
// land somewhere the plugin did not name.
export function tvSduiNavTarget(path: string): string | null {
  if (!isAllowedNavPath(path)) return null;
  if (path === "/home") return "/(auth)/(tabs)";
  if (path === "/search") return "/(auth)/(tabs)/search";
  if (path === "/settings") return "/(auth)/(tabs)/settings";
  const m = new RegExp(`^/(media|library|player)/(${ID})$`).exec(path);
  return m ? `/${m[1]}/${m[2]}` : null;
}

function SduiFocusable({ kind, label, selected, disabled, onPress, children }: SduiPressableProps) {
  return (
    <FocusableCard
      accessibilityLabel={label}
      accessibilityState={kind === "option" ? { selected: selected === true } : undefined}
      disabled={disabled}
      onPress={onPress}
      style={styles.focusable}
      focusedStyle={styles.focusedFlat}
    >
      {children}
    </FocusableCard>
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
  const { height: windowHeight } = useWindowDimensions();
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
    surface: "tv",
    onNavigate: (to) => {
      const target = tvSduiNavTarget(to);
      if (target) router.push(target as never);
    },
  });

  if (isError) {
    return (
      <View style={styles.error}>
        <Text style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.xs }}>{t("admin.plugin.frontLoadError")}</Text>
      </View>
    );
  }
  if (!doc || doc.nodes.length === 0) return null;
  const home = slot === "home.section";
  return (
    <View style={home ? styles.homeSurface : styles.surface}>
      <SduiView
        doc={doc}
        colors={theme.colors}
        fontSizes={{ body: FONT_SIZE.lg, small: FONT_SIZE.base }}
        busy={busy}
        onNavigate={navigate}
        onAction={runAction}
        resolveAsset={resolveAsset}
        renderVideo={(props) => <SduiVideo {...props} />}
        frameHeight={home ? homeBandHeight(windowHeight) : undefined}
        renderPressable={(props) => <SduiFocusable {...props} />}
        wide
      />
      {/* The last document stays; one quiet line says what did not happen.
          Its room is always kept: a surface that grew by a line under the
          remote would move the page and drop the focus. On the home the line
          lies over the foot of the widget instead: a line of room under it
          pushed the first row down far enough for the page to scroll the
          widget's top under the header. */}
      <View testID="sdui-surface-notice-line" style={home ? styles.noticeOver : styles.noticeLine}>
        {notice && (
          <Text testID="sdui-surface-notice" accessibilityLiveRegion="polite" numberOfLines={1} style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.xs }}>
            {t(notice === "action" ? "admin.plugin.sduiActionFailed" : "admin.plugin.sduiStale")}
          </Text>
        )}
      </View>
    </View>
  );
}

// The gutter of the home's rows (app/(auth)/(tabs)/index.tsx).
const HOME_GUTTER = 32;

// The height of a band on the home: the room the widget budget computes
// (homeWidgetBudget), without its floor of 160 and a few dp short of it. On
// a 1080p panel that floor left no room for the first row whole, and the
// page scrolled the band's top under the header; the room itself still did
// by 3 dp, measured on a set.
const HOME_BAND_SLACK = 4;
function homeBandHeight(panelHeight: number): number {
  const room = panelHeight - HOME_CHROME_HEIGHT - HOME_ROW_FOOTPRINT - HOME_BAND_SLACK;
  return Math.round(Math.min(320, Math.max(120, room)));
}

const styles = StyleSheet.create({
  // The page gutter of the television's screens, and a width a table stays
  // readable at on a wide panel.
  surface: { paddingHorizontal: 48, paddingVertical: 8, maxWidth: 1056 },
  // On the home a widget spans the rows under it: their gutter, full width.
  homeSurface: { paddingHorizontal: HOME_GUTTER },
  error: { paddingVertical: 8, paddingHorizontal: 48 },
  noticeLine: { height: 32, justifyContent: "flex-end" },
  noticeOver: { position: "absolute", left: HOME_GUTTER + 16, right: HOME_GUTTER + 16, bottom: 8, height: 32, justifyContent: "flex-end" },
  focusable: { alignSelf: "stretch" },
  // A row spans its panel, which clips its children: the card's focus zoom
  // would push the ring and the first letters past the panel's edges.
  focusedFlat: { transform: [{ scale: 1 }] },
});
