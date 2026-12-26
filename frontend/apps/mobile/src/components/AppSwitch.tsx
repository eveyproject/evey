import { Switch, type SwitchProps } from "react-native";
import { useTheme } from "../providers/ThemeProvider";

// A Switch in the theme's colours: left alone, Android paints the thumb in the
// system accent. The label is required: the text beside a switch is not its
// name, a screen reader said "switch, on" and nothing else.
export function AppSwitch(props: SwitchProps & { accessibilityLabel: string }) {
  const { colors } = useTheme();
  return <Switch trackColor={{ false: colors.border, true: colors.accent }} thumbColor="#ffffff" {...props} />;
}
