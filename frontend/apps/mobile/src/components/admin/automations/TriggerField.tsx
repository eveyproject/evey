import { useMemo, useState } from "react";
import { Modal, Pressable, ScrollView, StyleSheet, Text, TextInput, View } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import { useTheme } from "../../../providers/ThemeProvider";
import { SheetFrame } from "../../SheetFrame";
import { groupTriggers, triggerLabel } from "./triggerLabel";

interface Props {
  value: string;
  triggers: string[];
  onChange: (trigger: string) => void;
}

export function TriggerField({ value, triggers, onChange }: Props) {
  const theme = useTheme();
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const groups = useMemo(() => (open ? groupTriggers(t, triggers, query) : []), [open, t, triggers, query]);
  const title = t("admin.automations.trigger");
  const close = () => {
    setOpen(false);
    setQuery("");
  };

  return (
    <View style={{ gap: 6 }}>
      <Text style={[styles.label, { color: theme.colors.textMuted }]}>{title}</Text>
      <Pressable
        onPress={() => setOpen(true)}
        accessibilityRole="button"
        accessibilityLabel={`${title}: ${triggerLabel(t, value)}`}
        style={[styles.field, { backgroundColor: theme.colors.bg, borderRadius: theme.radii.md }]}
      >
        <View style={{ flex: 1, gap: 2 }}>
          <Text style={{ color: theme.colors.text, fontSize: 14 }}>{triggerLabel(t, value)}</Text>
          <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontFamily: "monospace" }}>{value}</Text>
        </View>
        <Ionicons name="chevron-down" size={18} color={theme.colors.textMuted} />
      </Pressable>

      {open ? (
        <Modal visible transparent animationType="slide" statusBarTranslucent navigationBarTranslucent onRequestClose={close}>
          <SheetFrame onClose={close} title={title} scroll={false}>
            <TextInput
              value={query}
              onChangeText={setQuery}
              placeholder={t("common.search", "Search")}
              accessibilityLabel={t("common.search", "Search")}
              placeholderTextColor={theme.colors.textMuted}
              autoCapitalize="none"
              autoCorrect={false}
              style={[styles.search, { backgroundColor: theme.colors.bg, color: theme.colors.text, borderRadius: theme.radii.md }]}
            />
            <ScrollView style={{ flexShrink: 1 }} contentContainerStyle={{ paddingHorizontal: 16, paddingBottom: 8 }} keyboardShouldPersistTaps="handled">
              {groups.length === 0 ? (
                <Text style={{ color: theme.colors.textMuted, textAlign: "center", paddingVertical: 24 }}>{t("common.noItemsMatch", "No items match the current filter.")}</Text>
              ) : (
                groups.map((group) => (
                  <View key={group.title}>
                    <Text style={[styles.group, { color: theme.colors.textMuted }]}>{group.title}</Text>
                    {group.items.map((item) => {
                      const on = item.value === value;
                      return (
                        <Pressable
                          key={item.value}
                          onPress={() => { onChange(item.value); close(); }}
                          accessibilityRole="radio"
                          accessibilityState={{ checked: on }}
                          accessibilityLabel={triggerLabel(t, item.value)}
                          style={styles.row}
                        >
                          <Text style={{ color: on ? theme.colors.accent : theme.colors.text, fontSize: 15, flex: 1 }}>{item.label}</Text>
                          {on ? <Ionicons name="checkmark" size={18} color={theme.colors.accent} /> : null}
                        </Pressable>
                      );
                    })}
                  </View>
                ))
              )}
            </ScrollView>
          </SheetFrame>
        </Modal>
      ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  label: { fontSize: 12, fontWeight: "600" },
  field: { flexDirection: "row", alignItems: "center", gap: 10, minHeight: 48, paddingHorizontal: 12, paddingVertical: 8 },
  search: { marginHorizontal: 16, marginTop: 10, marginBottom: 4, minHeight: 42, paddingHorizontal: 12, fontSize: 14 },
  group: { fontSize: 12, fontWeight: "700", textTransform: "uppercase", marginTop: 12, marginBottom: 2 },
  row: { flexDirection: "row", alignItems: "center", gap: 10, minHeight: 44 },
});
