import { ActivityIndicator, Pressable, Text, View } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTheme } from "../../providers/ThemeProvider";

interface ActionProps {
  icon: keyof typeof Ionicons.glyphMap;
  label: string;
  onPress: () => void;
  disabled?: boolean;
  testID?: string;
}

/** One of the equal cells under the play button: an icon over a short label. */
export function ActionCell({
  icon,
  label,
  a11yLabel,
  onPress,
  disabled,
  active,
  busy,
  progress,
  testID,
}: ActionProps & { a11yLabel?: string; active?: boolean; busy?: boolean; progress?: number | null }) {
  const theme = useTheme();
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      style={{
        flex: 1,
        minWidth: 0,
        minHeight: 56,
        alignItems: "center",
        justifyContent: "center",
        gap: 3,
        paddingHorizontal: 2,
        paddingVertical: 6,
        borderRadius: theme.radii.md,
        backgroundColor: theme.colors.surface,
        overflow: "hidden",
        opacity: disabled ? 0.6 : 1,
      }}
      accessible={true}
      accessibilityLabel={a11yLabel ?? label}
      accessibilityRole="button"
      testID={testID}
    >
      {progress != null && Number.isFinite(progress) ? (
        <View
          style={{
            position: "absolute",
            left: 0,
            top: 0,
            bottom: 0,
            width: `${Math.max(2, Math.min(100, progress * 100))}%`,
            backgroundColor: theme.colors.accent,
            opacity: 0.25,
          }}
        />
      ) : null}
      {busy ? (
        <ActivityIndicator size={20} color={theme.colors.text} />
      ) : (
        <Ionicons name={icon} size={20} color={active ? theme.colors.accent : theme.colors.text} />
      )}
      <Text
        style={{ color: theme.colors.text, fontSize: 11, fontWeight: "600", textAlign: "center" }}
        numberOfLines={1}
        maxFontSizeMultiplier={1.2}
      >
        {label}
      </Text>
    </Pressable>
  );
}

/** A full-width line of the "More" sheet. */
export function ActionRow({ icon, label, onPress, disabled, color, testID }: ActionProps & { color?: string }) {
  const theme = useTheme();
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      style={{ flexDirection: "row", alignItems: "center", gap: 14, minHeight: 48, opacity: disabled ? 0.5 : 1 }}
      accessible={true}
      accessibilityLabel={label}
      accessibilityRole="button"
      testID={testID}
    >
      <Ionicons name={icon} size={20} color={color ?? theme.colors.text} />
      <Text style={{ color: theme.colors.text, fontSize: 15, flex: 1 }}>{label}</Text>
    </Pressable>
  );
}
