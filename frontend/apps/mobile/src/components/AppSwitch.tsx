import { Switch, type SwitchProps } from "react-native";
import { useTheme } from "../providers/ThemeProvider";

// A Switch in the theme's colours: left alone, Android paints the thumb in the
// system accent.
export function AppSwitch(props: SwitchProps) {
  const { colors } = useTheme();
  return <Switch trackColor={{ false: colors.border, true: colors.accent }} thumbColor="#ffffff" {...props} />;
}
