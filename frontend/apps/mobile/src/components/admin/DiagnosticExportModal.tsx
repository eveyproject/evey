import { useState } from "react";
import { View, Text, Pressable, ActivityIndicator, ScrollView, Share } from "react-native";
import { useTranslation } from "react-i18next";
import { diagnosticFilename, diagnosticText, useDiagnosticReport } from "@evey/client";
import { toast } from "@evey/store";
import { useTheme } from "../../providers/ThemeProvider";
import { AppSwitch } from "../AppSwitch";
import { BottomSheet } from "../BottomSheet";
import { LoadFailed } from "../LoadFailed";
import { saveDiagnosticFile } from "./diagnosticFile";

// The file to attach to a bug report (web twin: DiagnosticExport). The whole
// file is shown before it leaves: the administrator sees what is sent.
export function DiagnosticExportModal({ onClose }: { onClose: () => void }) {
  const theme = useTheme();
  const { t } = useTranslation();
  const [withFFmpeg, setWithFFmpeg] = useState(false);
  const [busy, setBusy] = useState(false);
  const { data, isError, refetch } = useDiagnosticReport(withFFmpeg);
  const disabled = !data || isError || busy;

  // Share hands the text to a mail or a chat app in one step; Save writes the
  // file in a folder, to attach from a browser.
  const share = async () => {
    if (!data) return;
    setBusy(true);
    try {
      await Share.share({ title: diagnosticFilename(data), message: diagnosticText(data) });
    } catch {
      toast.error(t("admin.systemHealth.diagnostic.saveFailed"));
    } finally {
      setBusy(false);
    }
  };

  const save = async () => {
    if (!data) return;
    setBusy(true);
    try {
      if (await saveDiagnosticFile(diagnosticFilename(data), diagnosticText(data))) {
        toast.success(t("admin.systemHealth.diagnostic.saved"));
        onClose();
      }
    } catch {
      toast.error(t("admin.systemHealth.diagnostic.saveFailed"));
    } finally {
      setBusy(false);
    }
  };

  const action = (label: string, onPress: () => void, primary: boolean) => (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      accessibilityRole="button"
      accessibilityState={{ disabled }}
      style={{
        flex: 1, minHeight: 48, justifyContent: "center", alignItems: "center", borderRadius: theme.radii.md,
        borderWidth: primary ? 0 : 1, borderColor: theme.colors.border,
        backgroundColor: primary ? theme.colors.accent : "transparent", opacity: disabled ? 0.5 : 1,
      }}
    >
      <Text style={{ color: primary ? theme.colors.onAccent : theme.colors.text, fontWeight: "700" }}>{label}</Text>
    </Pressable>
  );

  return (
    <BottomSheet visible onClose={onClose} title={t("admin.systemHealth.diagnostic.title")}>
      <View style={{ gap: 10, paddingBottom: 8 }}>
        <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.systemHealth.diagnostic.intro")}</Text>
        <View style={{ flexDirection: "row", alignItems: "center", gap: 10, minHeight: 48 }}>
          <View style={{ flex: 1, gap: 2 }}>
            <Text style={{ color: theme.colors.text, fontSize: 13 }}>{t("admin.systemHealth.diagnostic.ffmpeg")}</Text>
            <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.systemHealth.diagnostic.ffmpegHint")}</Text>
          </View>
          <AppSwitch value={withFFmpeg} onValueChange={setWithFFmpeg} accessibilityLabel={t("admin.systemHealth.diagnostic.ffmpeg")} />
        </View>
        {withFFmpeg ? (
          <Text style={{ color: theme.colors.warning, fontSize: 12 }}>{t("admin.systemHealth.diagnostic.ffmpegWarning")}</Text>
        ) : null}
        <ScrollView
          nestedScrollEnabled
          accessibilityLabel={t("admin.systemHealth.diagnostic.preview")}
          style={{ maxHeight: 260, borderWidth: 1, borderColor: theme.colors.border, borderRadius: theme.radii.md }}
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
        <View style={{ flexDirection: "row", gap: 10 }}>
          {action(t("admin.systemHealth.diagnostic.share"), () => void share(), false)}
          {action(t("admin.systemHealth.diagnostic.save"), () => void save(), true)}
        </View>
      </View>
    </BottomSheet>
  );
}
