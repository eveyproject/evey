import type { ReactNode } from "react";
import { ScrollView, View, useWindowDimensions } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { useTheme } from "../providers/ThemeProvider";
import { useKeyboardHeight } from "../hooks/useKeyboardHeight";

// The signed-out screens: a centred column that scrolls between the status bar
// and the keyboard, and never stretches over a landscape window.
export function FormScreen({ children, maxWidth = 420, header = false }: { children: ReactNode; maxWidth?: number; /** A native header already covers the top. */ header?: boolean }) {
  const theme = useTheme();
  const insets = useSafeAreaInsets();
  const keyboard = useKeyboardHeight();
  const { width, height } = useWindowDimensions();
  return (
    <View
      style={{
        flex: 1,
        backgroundColor: theme.colors.bg,
        paddingTop: header ? 0 : insets.top,
        paddingLeft: insets.left,
        paddingRight: insets.right,
        paddingBottom: keyboard,
      }}
    >
      <ScrollView
        keyboardShouldPersistTaps="handled"
        style={{ flex: 1 }}
        contentContainerStyle={{
          flexGrow: 1,
          justifyContent: header ? "flex-start" : "center",
          alignItems: "center",
          paddingHorizontal: theme.spacing.xl,
          paddingTop: width > height ? theme.spacing.md : theme.spacing.xl,
          paddingBottom: theme.spacing.md + (keyboard ? 0 : insets.bottom),
        }}
      >
        <View style={{ width: "100%", maxWidth }}>{children}</View>
      </ScrollView>
    </View>
  );
}
