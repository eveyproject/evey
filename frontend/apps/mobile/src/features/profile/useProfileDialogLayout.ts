import { StyleSheet, useWindowDimensions } from "react-native";
import { useTheme } from "../../providers/ThemeProvider";

// The create and edit dialogs share one geometry: a single column upright, two
// columns on a short sideways screen, where one would hide most of the form.
export function useProfileDialogLayout() {
  const { spacing } = useTheme();
  const { width, height } = useWindowDimensions();
  const wide = width > height && width >= 600;
  return {
    maxWidth: wide ? 760 : 420,
    ...StyleSheet.create({
      fields: { flexDirection: "row", flexWrap: "wrap", justifyContent: "space-between", rowGap: spacing.md },
      field: { width: wide ? "48%" : "100%" },
      full: { width: "100%" },
    }),
  };
}
