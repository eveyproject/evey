import { useState } from "react";
import { View, Text, FlatList, Pressable, Modal, ActivityIndicator, ScrollView, StyleSheet } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { Stack } from "expo-router";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import {
  useAutomationServiceListAutomations,
  useAutomationServiceDeleteAutomation,
  useAutomationServiceSetAutomationEnabled,
  useAutomationServiceTestAutomation,
  useAutomationServiceListAutomationDeliveries,
  useAutomationServiceResendAutomationDelivery,
  getAutomationServiceListAutomationsQueryKey,
  getAutomationServiceListAutomationDeliveriesQueryKey,
  apiErrorMessage,
  type V1Automation,
} from "@evey/api";
import { toast, useDemoStore, demoLocks } from "@evey/store";
import { AppAlert as Alert } from "../../../src/components/AppAlert";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { AppSwitch } from "../../../src/components/AppSwitch";
import { useKeyboardHeight } from "../../../src/hooks/useKeyboardHeight";
import { LoadFailed } from "../../../src/components/LoadFailed";
import { AutomationForm } from "../../../src/components/admin/automations/AutomationForm";

type Tone = "success" | "error" | "warning" | "default";

function statusTone(code?: number, error?: string, outcome?: string): Tone {
  if (outcome === "uncertain") return "warning";
  if (!code && !error) return "default";
  return code && code >= 200 && code < 300 && !error ? "success" : "error";
}

function useToneColor() {
  const theme = useTheme();
  return (tone: Tone) =>
    tone === "success" ? theme.colors.success
      : tone === "error" ? theme.colors.error
        : tone === "warning" ? theme.colors.warning
          : theme.colors.textMuted;
}

function Deliveries({ id }: { id: string }) {
  const theme = useTheme();
  const { t } = useTranslation();
  const qc = useQueryClient();
  const toneColor = useToneColor();
  const { data, isLoading } = useAutomationServiceListAutomationDeliveries(id, { limit: 20 });
  const resendLocked = useDemoStore((st) => demoLocks(st, "/evey.v1.AutomationService/ResendAutomationDelivery"));
  const resend = useAutomationServiceResendAutomationDelivery({
    mutation: {
      onSuccess: () => {
        toast.success(t("admin.automations.resendQueued"));
        void qc.invalidateQueries({ queryKey: getAutomationServiceListAutomationDeliveriesQueryKey(id) });
      },
      onError: (e: Error) => toast.error(apiErrorMessage(e, t, t("admin.automations.resendFailed"))),
    },
  });
  if (isLoading) return <ActivityIndicator color={theme.colors.accent} />;
  const rows = data?.deliveries ?? [];
  if (rows.length === 0) return <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.automations.noDeliveries")}</Text>;
  return (
    <View style={{ gap: 6 }} testID="automation-deliveries">
      {rows.map((d) => (
        <View key={d.id} style={{ gap: 2 }}>
          <Text style={{ fontSize: 12, color: toneColor(statusTone(d.statusCode, d.error, d.outcome)), fontWeight: "600" }}>
            {d.statusCode ? `HTTP ${d.statusCode}` : t("admin.automations.noAnswer")}
            {d.outcome === "uncertain" ? ` · ${t("admin.automations.outcomeUncertain")}` : ""}
            <Text style={{ color: theme.colors.textMuted, fontWeight: "400" }}>
              {` · ${d.event ?? ""}`}
              {(d.attempts ?? 0) > 1 ? ` · ${t("admin.automations.attempts", { count: d.attempts })}` : ""}
              {d.test ? ` · ${t("admin.automations.testSend")}` : ""}
            </Text>
          </Text>
          {d.error ? <Text style={{ color: theme.colors.error, fontSize: 11 }}>{d.error}</Text> : null}
          <View style={{ flexDirection: "row", alignItems: "center", justifyContent: "space-between" }}>
            <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
              {d.sentAt ? new Date(d.sentAt).toLocaleString() : ""}
              {d.requestId ? ` · ${d.requestId}` : ""}
            </Text>
            {d.resendable && d.id ? (
              <Pressable
                onPress={() => d.id && resend.mutate({ automationId: id, deliveryId: d.id, data: {} })}
                disabled={resendLocked || resend.isPending}
                accessibilityRole="button"
                accessibilityLabel={t("admin.automations.resend")}
                accessibilityHint={d.outcome === "uncertain" ? t("admin.automations.resendUncertainHint") : undefined}
              >
                <Text style={{ color: theme.colors.accent, fontSize: 12, fontWeight: "600", opacity: resendLocked ? 0.5 : 1 }}>{t("admin.automations.resend")}</Text>
              </Pressable>
            ) : null}
          </View>
        </View>
      ))}
    </View>
  );
}

function AutomationRow({ a, onEdit }: { a: V1Automation; onEdit: (a: V1Automation) => void }) {
  const theme = useTheme();
  const { t } = useTranslation();
  const qc = useQueryClient();
  const toneColor = useToneColor();
  const [history, setHistory] = useState(false);
  const enableLocked = useDemoStore((st) => demoLocks(st, "/evey.v1.AutomationService/SetAutomationEnabled"));
  const testLocked = useDemoStore((st) => demoLocks(st, "/evey.v1.AutomationService/TestAutomation"));
  const deleteLocked = useDemoStore((st) => demoLocks(st, "/evey.v1.AutomationService/DeleteAutomation"));
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: getAutomationServiceListAutomationsQueryKey() });
    if (a.id) void qc.invalidateQueries({ queryKey: getAutomationServiceListAutomationDeliveriesQueryKey(a.id) });
  };
  const enable = useAutomationServiceSetAutomationEnabled({ mutation: { onSuccess: refresh } });
  const del = useAutomationServiceDeleteAutomation({
    mutation: { onSuccess: refresh, onError: (e: Error) => toast.error(apiErrorMessage(e, t, t("admin.automations.deleteFailed"))) },
  });
  const test = useAutomationServiceTestAutomation({
    mutation: {
      onSuccess: (res) => {
        refresh();
        const code = res.statusCode ?? 0;
        if (code >= 200 && code < 300 && !res.error) toast.success(t("admin.automations.testOk", { code }));
        else toast.error(t("admin.automations.testFailed", { reason: res.error || `HTTP ${code}` }));
      },
      onError: (e: Error) => toast.error(apiErrorMessage(e, t, t("admin.automations.testFailed", { reason: "" }))),
    },
  });

  const confirmDelete = () => {
    if (!a.id) return;
    const id = a.id;
    Alert.alert(t("admin.automations.deleteTitle"), t("admin.automations.deleteConfirm", { name: a.name }), [
      { text: t("common.cancel"), style: "cancel" },
      { text: t("common.delete"), style: "destructive", onPress: () => del.mutate({ id }) },
    ]);
  };

  const lan = a.network === "lan";
  return (
    <View style={[styles.card, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]} testID="automation-row">
      <View style={{ flexDirection: "row", alignItems: "flex-start", gap: 12 }}>
        <View style={{ flex: 1, gap: 4 }}>
          <Text style={{ color: theme.colors.text, fontSize: 15, fontWeight: "600" }}>{a.name}</Text>
          <Text style={{ color: lan ? theme.colors.warning : theme.colors.textMuted, fontSize: 11 }}>
            {lan ? t("admin.automations.networkLan") : t("admin.automations.networkPublic")}
            {` · ${t(`admin.automations.action_${a.action === "webhook" ? "webhook" : "http"}`)}`}
          </Text>
          {a.secretNeedsReentry ? (
            <Text style={{ color: theme.colors.warning, fontSize: 11 }}>{t("admin.secrets.reentryBadge")}</Text>
          ) : null}
          <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontFamily: "monospace" }} numberOfLines={2}>
            {a.trigger} → {a.method} {a.url}
          </Text>
          {a.plainHttpLan ? <Text style={{ color: theme.colors.warning, fontSize: 11 }}>{t("admin.automations.plainHttpWarning")}</Text> : null}
          {(a.lastStatusCode || a.lastError) ? (
            <Text style={{ fontSize: 11, color: theme.colors.textMuted }}>
              {t("admin.automations.lastSend")}{" "}
              <Text style={{ color: toneColor(statusTone(a.lastStatusCode, a.lastError, a.lastOutcome)), fontWeight: "600" }}>
                {a.lastStatusCode ? `HTTP ${a.lastStatusCode}` : t("admin.automations.noAnswer")}
              </Text>
              {a.lastError ? <Text style={{ color: theme.colors.error }}>{` ${a.lastError}`}</Text> : null}
            </Text>
          ) : null}
        </View>
        <AppSwitch
          value={!!a.enabled}
          disabled={enableLocked || enable.isPending}
          onValueChange={() => { if (a.id) enable.mutate({ id: a.id, data: { enabled: !a.enabled } }); }}
          accessibilityLabel={a.enabled ? t("common.disable") : t("common.enable")}
        />
      </View>
      <View style={styles.actions}>
        <Pressable onPress={() => a.id && test.mutate({ id: a.id, data: {} })} disabled={testLocked || test.isPending} accessibilityRole="button" accessibilityLabel={t("common.test")} style={[styles.actionBtn, { borderColor: theme.colors.border, opacity: testLocked ? 0.5 : 1 }]}>
          {test.isPending ? <ActivityIndicator size="small" color={theme.colors.accent} /> : <Text style={{ color: theme.colors.text, fontSize: 12 }}>{t("common.test")}</Text>}
        </Pressable>
        <Pressable onPress={() => setHistory((h) => !h)} accessibilityRole="button" accessibilityLabel={t("admin.automations.history")} accessibilityState={{ expanded: history }} style={[styles.actionBtn, { borderColor: theme.colors.border }]}>
          <Text style={{ color: theme.colors.text, fontSize: 12 }}>{t("admin.automations.history")}</Text>
        </Pressable>
        <Pressable onPress={() => onEdit(a)} accessibilityRole="button" accessibilityLabel={t("common.edit")} style={[styles.actionBtn, { borderColor: theme.colors.border }]}>
          <Text style={{ color: theme.colors.text, fontSize: 12 }}>{t("common.edit")}</Text>
        </Pressable>
        <Pressable onPress={confirmDelete} disabled={deleteLocked || del.isPending} accessibilityRole="button" accessibilityLabel={t("common.delete")} style={[styles.actionBtn, { borderColor: theme.colors.error, opacity: deleteLocked ? 0.5 : 1 }]}>
          <Text style={{ color: theme.colors.error, fontSize: 12 }}>{t("common.delete")}</Text>
        </Pressable>
      </View>
      {history && a.id ? <Deliveries id={a.id} /> : null}
    </View>
  );
}

// Web parity (admin/automations): Evey events sent to the administrator's own
// tools, built, tried and followed from the phone.
export default function AdminAutomationsScreen() {
  const theme = useTheme();
  const { t } = useTranslation();
  const qc = useQueryClient();
  const insets = useSafeAreaInsets();
  const keyboard = useKeyboardHeight();
  const createLocked = useDemoStore((st) => demoLocks(st, "/evey.v1.AutomationService/SaveAutomation"));
  const [editing, setEditing] = useState<V1Automation | "new" | null>(null);
  const { data, isLoading, isError, refetch } = useAutomationServiceListAutomations();
  const list = data?.automations ?? [];

  function onSaved() {
    void qc.invalidateQueries({ queryKey: getAutomationServiceListAutomationsQueryKey() });
    setEditing(null);
  }

  return (
    <View style={{ flex: 1, backgroundColor: theme.colors.bg }}>
      <Stack.Screen options={{
        headerShown: true,
        title: t("admin.automations.title"),
        headerStyle: { backgroundColor: theme.colors.surface },
        headerTintColor: theme.colors.text,
        headerRight: () => (
          <Pressable
            onPress={() => setEditing("new")}
            disabled={createLocked}
            style={{ marginRight: 16, opacity: createLocked ? 0.5 : 1 }}
            accessibilityRole="button"
            accessibilityLabel={t("admin.automations.create")}
            accessibilityHint={createLocked ? t("common.demo.locked") : undefined}
          >
            <Ionicons name="add" size={24} color={theme.colors.accent} />
          </Pressable>
        ),
      }} />
      {isLoading ? (
        <View style={styles.center}><ActivityIndicator color={theme.colors.accent} size="large" /></View>
      ) : isError ? (
        <LoadFailed onRetry={() => void refetch()} />
      ) : (
        <FlatList
          data={list}
          keyExtractor={(a: V1Automation) => a.id ?? a.name ?? ""}
          contentContainerStyle={{ padding: 16, gap: 8 }}
          refreshing={false}
          onRefresh={refetch}
          ListHeaderComponent={<Text style={{ color: theme.colors.textMuted, fontSize: 13, marginBottom: 8 }}>{t("admin.automations.subtitle")}</Text>}
          renderItem={({ item }: { item: V1Automation }) => <AutomationRow a={item} onEdit={setEditing} />}
          ListEmptyComponent={
            <View style={{ alignItems: "center", paddingTop: 60 }}>
              <Text style={{ color: theme.colors.textMuted, textAlign: "center" }}>{t("admin.automations.empty")}</Text>
            </View>
          }
        />
      )}
      <Modal visible={editing !== null} animationType="slide" statusBarTranslucent navigationBarTranslucent onRequestClose={() => setEditing(null)}>
        <View style={{ flex: 1, backgroundColor: theme.colors.surface, paddingTop: insets.top, paddingBottom: keyboard, paddingLeft: insets.left, paddingRight: insets.right }}>
          <View style={styles.sheetHeader}>
            <Text style={{ color: theme.colors.text, fontSize: 18, fontWeight: "700", flex: 1 }}>
              {editing === "new" ? t("admin.automations.create") : t("admin.automations.edit")}
            </Text>
            <Pressable onPress={() => setEditing(null)} hitSlop={10} accessibilityRole="button" accessibilityLabel={t("common.close", "Close")}>
              <Ionicons name="close" size={24} color={theme.colors.text} />
            </Pressable>
          </View>
          <ScrollView contentContainerStyle={{ padding: 16, paddingBottom: (keyboard > 0 ? 0 : insets.bottom) + 24 }} keyboardShouldPersistTaps="handled">
            {editing !== null && <AutomationForm existing={editing === "new" ? undefined : editing} onSaved={onSaved} />}
          </ScrollView>
        </View>
      </Modal>
    </View>
  );
}

const styles = StyleSheet.create({
  center: { flex: 1, justifyContent: "center", alignItems: "center" },
  card: { padding: 14, gap: 10 },
  actions: { flexDirection: "row", flexWrap: "wrap", gap: 8 },
  actionBtn: { borderWidth: 1, borderRadius: 6, paddingHorizontal: 10, paddingVertical: 6, minWidth: 56, alignItems: "center" },
  sheetHeader: { flexDirection: "row", alignItems: "center", paddingHorizontal: 16, paddingVertical: 12 },
});
