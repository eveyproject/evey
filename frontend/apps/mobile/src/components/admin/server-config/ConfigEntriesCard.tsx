import { useState } from "react";
import { View, Text, TextInput, Pressable, StyleSheet } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import { useTheme } from "../../../providers/ThemeProvider";
import { AppAlert as Alert } from "../../AppAlert";
import { SaveButton } from "../settings/SaveButton";
import type { ConfigEntry, SaveEntry } from "./types";

// Past this a value (a JSON blob) would bury the entries under it.
const LONG_VALUE = 120;

interface ConfigEntriesCardProps {
  entries: ConfigEntry[] | undefined;
  saveEntry: SaveEntry;
  deleteEntry: (key: string) => void;
  saving: boolean;
}

// Raw key/value CRUD over server_config, the mobile counterpart of the web's
// ConfigEntriesTable (ConfigRow + AddEntryRow). The web's operator-flag
// datalist/hints are web-only (no datalist idiom on mobile); the exact key
// can still be typed by hand, same as the web before the catalog existed.
export function ConfigEntriesCard({ entries, saveEntry, deleteEntry, saving }: ConfigEntriesCardProps) {
  const theme = useTheme();
  const { t } = useTranslation();

  const [editingKey, setEditingKey] = useState<string | null>(null);
  const [editValue, setEditValue] = useState("");
  const [expandedKey, setExpandedKey] = useState<string | null>(null);
  const [newKey, setNewKey] = useState("");
  const [newValue, setNewValue] = useState("");

  const isLong = (entry: ConfigEntry) => (entry.value ?? "").length > LONG_VALUE;

  function startEdit(entry: ConfigEntry) {
    setEditingKey(entry.key);
    setEditValue(entry.value ?? "");
  }

  function handleSaveEdit() {
    if (editingKey === null) return;
    saveEntry({ key: editingKey, value: editValue });
    setEditingKey(null);
  }

  function handleDelete(key: string) {
    Alert.alert(
      t("common.delete", "Delete"),
      t("admin.serverConfig.deleteEntryConfirm", "Delete the entry {{key}}?", { key }),
      [
        { text: t("common.cancel", "Cancel"), style: "cancel" },
        { text: t("common.delete", "Delete"), style: "destructive", onPress: () => deleteEntry(key) },
      ],
    );
  }

  function handleAdd() {
    if (!newKey.trim()) return;
    saveEntry(
      { key: newKey.trim(), value: newValue },
      {
        onSuccess: () => {
          setNewKey("");
          setNewValue("");
        },
      },
    );
  }

  const inputStyle = [
    styles.input,
    { backgroundColor: theme.colors.surfaceRaised, color: theme.colors.text, borderColor: theme.colors.border },
  ];

  return (
    <View style={{ gap: 10, paddingBottom: 12 }}>
      {(entries ?? []).map((entry) => (
        <View
          key={entry.key}
          style={{
            backgroundColor: theme.colors.surfaceRaised,
            borderWidth: StyleSheet.hairlineWidth,
            borderColor: theme.colors.border,
            borderRadius: theme.radii.sm,
            padding: 10,
            gap: 6,
          }}
        >
          <Text style={{ color: theme.colors.text, fontSize: 13, fontFamily: "monospace", flexShrink: 1 }}>{entry.key}</Text>
          {editingKey === entry.key ? (
            <View style={{ gap: 8 }}>
              <TextInput
                disableFullscreenUI
                testID={`entry-edit-${entry.key}`}
                accessibilityLabel={entry.key}
                style={[inputStyle, { backgroundColor: theme.colors.bg }]}
                value={editValue}
                onChangeText={setEditValue}
                autoCapitalize="none"
                autoCorrect={false}
                autoFocus
              />
              <View style={{ flexDirection: "row", gap: 8 }}>
                <Pressable
                  onPress={() => setEditingKey(null)}
                  accessibilityRole="button"
                  style={[styles.editBtn, { backgroundColor: theme.colors.bg, borderRadius: theme.radii.md }]}
                >
                  <Text style={{ color: theme.colors.text, fontSize: 14, fontWeight: "600" }}>{t("common.cancel", "Cancel")}</Text>
                </Pressable>
                <Pressable
                  testID={`entry-save-${entry.key}`}
                  onPress={handleSaveEdit}
                  disabled={saving}
                  accessibilityRole="button"
                  style={[styles.editBtn, { backgroundColor: theme.colors.accent, borderRadius: theme.radii.md, opacity: saving ? 0.5 : 1 }]}
                >
                  <Text style={{ color: theme.colors.onAccent, fontSize: 14, fontWeight: "600" }}>{t("common.save", "Save")}</Text>
                </Pressable>
              </View>
            </View>
          ) : (
            <View style={{ gap: 6 }}>
              <Text style={{ color: theme.colors.textMuted, fontSize: 12, fontFamily: "monospace" }} numberOfLines={isLong(entry) && expandedKey !== entry.key ? 3 : undefined}>{entry.value}</Text>
              <View style={{ flexDirection: "row", alignItems: "center", justifyContent: "flex-end", gap: 4 }}>
                {isLong(entry) && (
                  <Pressable
                    testID={`entry-expand-${entry.key}`}
                    onPress={() => setExpandedKey(expandedKey === entry.key ? null : entry.key)}
                    accessibilityRole="button"
                    accessibilityState={{ expanded: expandedKey === entry.key }}
                    style={{ minHeight: 40, justifyContent: "center", marginRight: "auto" }}
                  >
                    <Text style={{ color: theme.colors.accent, fontSize: 13, fontWeight: "600" }}>
                      {expandedKey === entry.key ? t("common.showLess", "Show less") : t("common.showAll", "Show all")}
                    </Text>
                  </Pressable>
                )}
                <Pressable
                  testID={`entry-editbtn-${entry.key}`}
                  onPress={() => startEdit(entry)}
                  style={styles.iconBtn}
                  accessible={true}
                  accessibilityLabel={`${t("common.edit", "Edit")} ${entry.key}`}
                  accessibilityRole="button"
                >
                  <Ionicons name="pencil-outline" size={18} color={theme.colors.accent} />
                </Pressable>
                <Pressable
                  testID={`entry-delete-${entry.key}`}
                  onPress={() => handleDelete(entry.key)}
                  style={styles.iconBtn}
                  accessible={true}
                  accessibilityLabel={`${t("common.delete", "Delete")} ${entry.key}`}
                  accessibilityRole="button"
                >
                  <Ionicons name="trash-outline" size={18} color={theme.colors.error} />
                </Pressable>
              </View>
            </View>
          )}
        </View>
      ))}

      <View style={{ gap: 8, paddingTop: 6 }}>
        <TextInput
          disableFullscreenUI
          testID="entry-new-key"
          style={inputStyle}
          value={newKey}
          onChangeText={setNewKey}
          placeholder={t("admin.serverConfig.tableHeaders.key", "Key")}
          placeholderTextColor={theme.colors.textMuted}
          autoCapitalize="none"
          autoCorrect={false}
        />
        <TextInput
          disableFullscreenUI
          testID="entry-new-value"
          style={inputStyle}
          value={newValue}
          onChangeText={setNewValue}
          placeholder={t("admin.serverConfig.tableHeaders.value", "Value")}
          placeholderTextColor={theme.colors.textMuted}
          autoCapitalize="none"
          autoCorrect={false}
        />
        <SaveButton testID="entry-add" label={t("common.add", "Add")} onPress={handleAdd} disabled={!newKey.trim() || saving} />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  editBtn: { flex: 1, minHeight: 44, alignItems: "center", justifyContent: "center" },
  iconBtn: { width: 40, height: 40, alignItems: "center", justifyContent: "center" },
  input: { borderWidth: 1, borderRadius: 8, paddingHorizontal: 12, paddingVertical: 9, fontSize: 13 },
});
