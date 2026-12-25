import type { ComponentType, ReactNode } from "react";
import { Pressable, ScrollView, StyleSheet, Text, View, useWindowDimensions } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { useTranslation } from "react-i18next";
import { FONT_SIZE } from "@evey/theme";
import { useTheme } from "../providers/ThemeProvider";
import { useKeyboardHeight } from "../hooks/useKeyboardHeight";

export interface SheetFrameProps {
  onClose: () => void;
  title?: ReactNode;
  children: ReactNode;
  /** Stays visible under the scrolling content: the actions. */
  footer?: ReactNode;
  placement?: "bottom" | "center";
  /** false when the content scrolls by itself (a FlatList with flexShrink: 1). */
  scroll?: boolean;
  maxWidth?: number;
  /** The box itself, for a caller that animates it. */
  Box?: ComponentType<any>;
  boxStyle?: object;
}

// The content of a transparent <Modal>: backdrop plus a box that never leaves
// the window, its insets and the space above the keyboard. The title and the
// footer stay put, the content scrolls between them.
export function SheetFrame({
  onClose, title, children, footer, placement = "bottom", scroll = true, maxWidth = placement === "center" ? 480 : 640, Box = View, boxStyle,
}: SheetFrameProps) {
  const theme = useTheme();
  const { t } = useTranslation();
  const insets = useSafeAreaInsets();
  const keyboard = useKeyboardHeight();
  const { width, height } = useWindowDimensions();
  const bottom = placement === "bottom";
  const side = bottom ? 0 : 16;
  const tall = height > width && keyboard === 0;
  return (
    <View
      style={[styles.frame, {
        justifyContent: bottom ? "flex-end" : "center",
        backgroundColor: theme.colors.overlay,
        paddingTop: insets.top + 8,
        paddingLeft: insets.left + side,
        paddingRight: insets.right + side,
        paddingBottom: bottom ? keyboard : Math.max(keyboard, insets.bottom) + 8,
      }]}
    >
      <Pressable
        style={StyleSheet.absoluteFill}
        onPress={onClose}
        accessible={true}
        accessibilityLabel={t("common.close", "Close")}
        accessibilityRole="button"
      />
      <Box
        style={[
          styles.box,
          bottom ? styles.bottomBox : styles.centerBox,
          {
            maxWidth,
            maxHeight: tall ? "85%" : "100%",
            backgroundColor: theme.colors.surface,
            paddingBottom: bottom && keyboard === 0 ? insets.bottom + 12 : 12,
          },
          boxStyle,
        ]}
      >
        {bottom && <View style={[styles.handle, { backgroundColor: theme.colors.textMuted }]} />}
        {title ? (
          <Text style={[styles.title, { color: theme.colors.text, borderBottomColor: theme.colors.divider }]}>{title}</Text>
        ) : null}
        {scroll ? (
          <ScrollView style={styles.shrink} contentContainerStyle={styles.content} bounces={false} keyboardShouldPersistTaps="handled">
            {children}
          </ScrollView>
        ) : (
          <View style={styles.shrink}>{children}</View>
        )}
        {footer ? <View style={styles.footer}>{footer}</View> : null}
      </Box>
    </View>
  );
}

const styles = StyleSheet.create({
  frame: { flex: 1, alignItems: "center" },
  box: { width: "100%", flexShrink: 1, overflow: "hidden" },
  bottomBox: { borderTopLeftRadius: 16, borderTopRightRadius: 16 },
  centerBox: { borderRadius: 16, paddingTop: 16 },
  handle: { width: 36, height: 4, borderRadius: 2, alignSelf: "center", marginTop: 10, marginBottom: 8 },
  title: {
    fontSize: FONT_SIZE.base,
    fontWeight: "600",
    textAlign: "center",
    paddingHorizontal: 16,
    paddingBottom: 12,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  shrink: { flexGrow: 0, flexShrink: 1 },
  content: { paddingHorizontal: 16, paddingVertical: 8 },
  footer: { flexDirection: "row", justifyContent: "flex-end", gap: 8, paddingHorizontal: 16, paddingTop: 12 },
});
