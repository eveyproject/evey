import type { ReactNode } from "react";
import { Platform, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { useTheme } from "../providers/ThemeProvider";
import { useKeyboardHeight } from "../hooks/useKeyboardHeight";

// The body of a screen under its header: it keeps its content out of the
// camera cutout when the phone is on its side and above the keyboard. Beside
// the icon rail (`rail`) the left inset is the rail's.
export function ScreenFrame({ rail = false, children }: { rail?: boolean; children: ReactNode }) {
  const theme = useTheme();
  const { left, right } = useSafeAreaInsets();
  const keyboard = useKeyboardHeight();
  return (
    <View
      style={{
        flex: 1,
        backgroundColor: theme.colors.bg,
        paddingLeft: rail ? 0 : left,
        paddingRight: right,
        // iOS scroll views make room for the keyboard themselves.
        paddingBottom: Platform.OS === "android" ? keyboard : 0,
      }}
    >
      {children}
    </View>
  );
}
