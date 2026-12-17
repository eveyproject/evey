import { useState } from "react";
import { View, Text, Pressable, ActivityIndicator, ScrollView, Modal, Switch } from "react-native";
import { useTranslation } from "react-i18next";
import { diagnosticFilename, diagnosticText, useDiagnosticReport } from "@evey/client";
import { toast } from "@evey/store";
import { useTheme } from "../../providers/ThemeProvider";
import { LoadFailed } from "../LoadFailed";
import { saveDiagnosticFile } from "./diagnosticFile";

// The file to attach to a bug report (web twin: DiagnosticExport). The whole
// file is shown before it is saved: the administrator sees what leaves.
export function DiagnosticExportModal({ onClose }: { onClose: () => void }) {
  const theme = useTheme();
  const { t } = useTranslation();
  const [withFFmpeg, setWithFFmpeg] = useState(false);
  const [saving, setSaving] = useState(false);
  const { data, isError, refetch } = useDiagnosticReport(withFFmpeg);
  const disabled = !data || isError || saving;

  const save = async () => {
    if (!data) return;
    setSaving(true);
    try {
      if (await saveDiagnosticFile(diagnosticFilename(data), diagnosticText(data))) {
        toast.success(t("admin.systemHealth.diagnostic.saved"));
        onClose();
      }
    } catch {
      toast.error(t("admin.systemHealth.diagnostic.saveFailed"));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal visible transparent animationType="slide" onRequestClose={onClose}>
      <Pressable style={{ flex: 1, backgroundColor: "rgba(0,0,0,0.5)" }} onPress={onClose} />
      <View
        style={{
          position: "absolute", left: 0, right: 0, bottom: 0, padding: 16, paddingBottom: 28, maxHeight: "88%", gap: 10,
          backgroundColor: theme.colors.surface, borderTopLeftRadius: theme.radii.lg, borderTopRightRadius: theme.radii.lg,
        }}
      >
        <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", gap: 8 }}>
          <Text style={{ color: theme.colors.text, fontSize: 16, fontWeight: "700", flex: 1 }}>{t("admin.systemHealth.diagnostic.title")}</Text>
          <Pressable onPress={onClose} accessibilityRole="button">
            <Text style={{ color: theme.colors.accent, fontWeight: "600" }}>{t("common.close")}</Text>
          </Pressable>
        </View>
        <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.systemHealth.diagnostic.intro")}</Text>
        <View style={{ flexDirection: "row", alignItems: "center", gap: 10 }}>
          <Text style={{ color: theme.colors.text, fontSize: 13, flex: 1 }}>{t("admin.systemHealth.diagnostic.ffmpeg")}</Text>
          <Switch value={withFFmpeg} onValueChange={setWithFFmpeg} accessibilityLabel={t("admin.systemHealth.diagnostic.ffmpeg")} />
        </View>
        {withFFmpeg ? (
          <Text style={{ color: theme.colors.warning, fontSize: 12 }}>{t("admin.systemHealth.diagnostic.ffmpegWarning")}</Text>
        ) : null}
        <ScrollView
          style={{ maxHeight: 320, borderWidth: 1, borderColor: theme.colors.border, borderRadius: theme.radii.md }}
          contentContainerStyle={{ padding: 10 }}
        >
          {isError ? (
            <LoadFailed inline onRetry={() => void refetch()} />
          ) : data ? (
            <Text selectable style={{ color: theme.colors.text, fontSize: 11, fontFamily: "monospace" }}>{diagnosticText(data)}</Text>
          ) : (
            <ActivityIndicator color={theme.colors.accent} style={{ paddingVertical: 16 }} />
          )}
        </ScrollView>
        <Pressable
          onPress={() => void save()}
          disabled={disabled}
          accessibilityRole="button"
          style={{ backgroundColor: theme.colors.accent, borderRadius: theme.radii.md, paddingVertical: 12, alignItems: "center", opacity: disabled ? 0.5 : 1 }}
        >
          <Text style={{ color: theme.colors.onAccent, fontWeight: "700" }}>{t("admin.systemHealth.diagnostic.save")}</Text>
        </Pressable>
      </View>
    </Modal>
  );
}
