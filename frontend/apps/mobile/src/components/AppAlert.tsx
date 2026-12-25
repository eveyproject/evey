import { useSyncExternalStore } from "react";
import { Alert, Modal, Platform, Pressable, StyleSheet, Text, View, type AlertButton } from "react-native";
import { useTranslation } from "react-i18next";
import { FONT_SIZE } from "@evey/theme";
import { useTheme } from "../providers/ThemeProvider";
import { SheetFrame } from "./SheetFrame";

type AlertArgs = Parameters<typeof Alert.alert>;

let queue: AlertArgs[] = [];
const listeners = new Set<() => void>();
const setQueue = (next: AlertArgs[]) => {
  queue = next;
  listeners.forEach((l) => l());
};
const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => { listeners.delete(l); };
};

// Same call as Alert.alert, drawn in the app's theme: Android's own dialog is
// white with every button in the same colour. iOS keeps its native one, which
// also shows above an open modal.
export const AppAlert = {
  alert(...args: AlertArgs): void {
    if (listeners.size === 0 || Platform.OS !== "android") Alert.alert(...args);
    else setQueue([...queue, args]);
  },
};

// Mounted once, at the root.
export function AppAlertHost() {
  const theme = useTheme();
  const { t } = useTranslation();
  const current = useSyncExternalStore(subscribe, () => queue[0]);
  if (!current) return null;

  const [title, message, given] = current;
  const buttons: AlertButton[] = given?.length ? given : [{ text: t("common.close", "Close") }];
  const press = (button?: AlertButton) => {
    setQueue(queue.slice(1));
    button?.onPress?.();
  };
  const dismiss = () => press(buttons.find((b) => b.style === "cancel"));

  return (
    <Modal visible transparent animationType="fade" statusBarTranslucent navigationBarTranslucent onRequestClose={dismiss}>
      <SheetFrame
        placement="center"
        maxWidth={420}
        onClose={dismiss}
        footer={
          <View style={[styles.buttons, buttons.length > 2 && styles.column]}>
            {buttons.map((b, i) => {
              const destructive = b.style === "destructive";
              const cancel = b.style === "cancel";
              const fill = destructive ? theme.colors.danger : cancel ? theme.colors.surfaceRaised : theme.colors.accent;
              const ink = destructive ? theme.colors.onDanger : cancel ? theme.colors.text : theme.colors.onAccent;
              return (
                <Pressable
                  key={i}
                  onPress={() => press(b)}
                  style={[styles.button, { backgroundColor: fill, borderRadius: theme.radii.md }]}
                  accessible={true}
                  accessibilityRole="button"
                  accessibilityLabel={b.text}
                >
                  <Text style={{ color: ink, fontSize: FONT_SIZE.sm, fontWeight: "600", textAlign: "center" }}>{b.text}</Text>
                </Pressable>
              );
            })}
          </View>
        }
      >
        <Text style={{ color: theme.colors.text, fontSize: FONT_SIZE.lg, fontWeight: "700" }} accessibilityRole="header">{title}</Text>
        {message ? <Text style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.sm, marginTop: 8 }}>{message}</Text> : null}
      </SheetFrame>
    </Modal>
  );
}

const styles = StyleSheet.create({
  buttons: { flex: 1, flexDirection: "row", flexWrap: "wrap", justifyContent: "flex-end", gap: 8 },
  column: { flexDirection: "column" },
  button: { minHeight: 44, paddingHorizontal: 18, paddingVertical: 10, justifyContent: "center" },
});
