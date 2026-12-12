import { useState } from "react";
import { View, Text, TextInput, Pressable, Switch, ActivityIndicator, StyleSheet } from "react-native";
import { useTranslation } from "react-i18next";
import {
  useAutomationServiceProbeAutomationTarget,
  useAutomationServicePreviewAutomation,
  useAutomationServiceSaveAutomation,
  useAutomationServiceListAutomationTriggers,
  useLibraryServiceListLibraries,
  useUserServiceListUsers,
  apiErrorMessage,
  type V1Automation,
  type V1AutomationPreview,
  type V1AutomationTargetProbe,
} from "@evey/api";
import {
  HTTP_METHODS,
  buildSaveRequest,
  draftFrom,
  emptyDraft,
  exampleBody,
  insertVariable,
  urlOrigin,
  type AutomationDraft,
  type InjectMode,
} from "@evey/client";
import { toast, useDemoStore, demoLocks } from "@evey/store";
import { useTheme } from "../../../providers/ThemeProvider";

interface Props {
  existing?: V1Automation;
  onSaved: () => void;
}

type Option = { value: string; label: string };

// One choice among a few, as a row of chips: the phone's stand-in for the
// web form's selects.
function Choice({ label, value, options, onChange }: { label: string; value: string; options: Option[]; onChange: (v: string) => void }) {
  const theme = useTheme();
  return (
    <View style={{ gap: 6 }}>
      <Text style={[styles.label, { color: theme.colors.textMuted }]}>{label}</Text>
      <View style={styles.chips} accessibilityRole="radiogroup" accessibilityLabel={label}>
        {options.map((o) => {
          const on = o.value === value;
          return (
            <Pressable
              key={o.value || "any"}
              onPress={() => onChange(o.value)}
              accessibilityRole="radio"
              accessibilityState={{ checked: on }}
              accessibilityLabel={o.label}
              style={[styles.chip, { borderColor: on ? theme.colors.accent : theme.colors.border, backgroundColor: theme.colors.surfaceRaised }]}
            >
              <Text style={{ color: on ? theme.colors.text : theme.colors.textMuted, fontSize: 12 }}>{o.label}</Text>
            </Pressable>
          );
        })}
      </View>
    </View>
  );
}

function Field({ label, ...input }: { label: string } & React.ComponentProps<typeof TextInput>) {
  const theme = useTheme();
  return (
    <View style={{ gap: 6 }}>
      <Text style={[styles.label, { color: theme.colors.textMuted }]}>{label}</Text>
      <TextInput
        accessibilityLabel={label}
        placeholderTextColor={theme.colors.textMuted}
        autoCapitalize="none"
        autoCorrect={false}
        {...input}
        style={[styles.input, { backgroundColor: theme.colors.bg, color: theme.colors.text, borderRadius: theme.radii.md }, input.multiline ? styles.multiline : null, input.style]}
      />
    </View>
  );
}

// Web parity (features/admin/automations/AutomationForm.tsx): the same draft,
// the same rules (shared from @evey/client), laid out for a phone.
export function AutomationForm({ existing, onSaved }: Props) {
  const theme = useTheme();
  const { t } = useTranslation();
  const [d, setD] = useState<AutomationDraft>(() => (existing ? draftFrom(existing) : emptyDraft()));
  const [probe, setProbe] = useState<V1AutomationTargetProbe | undefined>();
  const [probedOrigin, setProbedOrigin] = useState("");
  const [preview, setPreview] = useState<V1AutomationPreview | undefined>();
  const [bodyCaret, setBodyCaret] = useState<number | null>(null);
  const locked = useDemoStore((st) => demoLocks(st, "/evey.v1.AutomationService/SaveAutomation"));

  const { data: meta } = useAutomationServiceListAutomationTriggers();
  const { data: libs } = useLibraryServiceListLibraries();
  const { data: users } = useUserServiceListUsers();

  const probeMut = useAutomationServiceProbeAutomationTarget({
    mutation: {
      // The answer is about the address that was sent, not the one on screen
      // when it arrives: an address typed meanwhile stays unchecked.
      onSuccess: (res, vars) => {
        setProbe(res);
        setProbedOrigin(urlOrigin(vars.data.url ?? ""));
      },
      onError: (err: Error) => {
        setProbe(undefined);
        toast.error(apiErrorMessage(err, t, t("admin.automations.checkFailed")));
      },
    },
  });
  const previewMut = useAutomationServicePreviewAutomation({
    mutation: {
      onSuccess: (res) => setPreview(res),
      onError: (err: Error) => {
        setPreview(undefined);
        toast.error(apiErrorMessage(err, t, t("admin.automations.previewFailed")));
      },
    },
  });
  const save = useAutomationServiceSaveAutomation({
    mutation: {
      onSuccess: () => {
        toast.success(t("admin.automations.saved"));
        onSaved();
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t("admin.automations.saveFailed"))),
    },
  });

  const set = <K extends keyof AutomationDraft>(k: K, v: AutomationDraft[K]) => setD((prev) => ({ ...prev, [k]: v }));
  const checked = !!probe && probedOrigin === urlOrigin(d.url) && probedOrigin !== "";
  const isRequestTrigger = d.trigger.startsWith("media.request.");
  const variables = [...(isRequestTrigger ? meta?.requestVariables ?? [] : []), ...(meta?.commonVariables ?? [])];

  function addVariable(name: string) {
    const res = insertVariable(d.bodyTemplate, bodyCaret ?? d.bodyTemplate.length, name);
    set("bodyTemplate", res.value);
    setBodyCaret(res.caret);
  }

  function simulate() {
    const req = buildSaveRequest(d, probe);
    if (!req) {
      toast.error(t("admin.automations.headersInvalid"));
      return;
    }
    previewMut.mutate({ data: { ...req, secret: undefined } });
  }

  function submit() {
    const req = buildSaveRequest(d, probe);
    if (!req) {
      toast.error(t("admin.automations.headersInvalid"));
      return;
    }
    save.mutate({ data: req });
  }

  const libraryOptions: Option[] = [
    { value: "", label: t("admin.automations.anyLibrary") },
    ...(libs?.libraries ?? []).map((l) => ({ value: l.id ?? "", label: l.name ?? "" })),
  ];
  const userOptions: Option[] = [
    { value: "", label: t("admin.automations.anyUser") },
    ...(users?.users ?? []).map((u) => ({ value: u.id ?? "", label: u.username ?? "" })),
  ];
  const canSave = checked && !!d.name.trim() && !locked && !save.isPending;
  const secretPlaceholder = existing?.hasSecret ? t("admin.automations.secretKept") : "";

  return (
    <View style={{ gap: 16 }}>
      <Field label={t("admin.automations.name")} value={d.name} onChangeText={(v) => set("name", v)} maxLength={80} autoCapitalize="sentences" />

      <View style={{ gap: 4 }}>
        <Choice
          label={t("admin.automations.trigger")}
          value={d.trigger}
          onChange={(v) => set("trigger", v)}
          options={(meta?.triggers ?? [d.trigger]).map((tr) => ({ value: tr, label: t(`admin.automations.triggerLabel.${tr.replaceAll(".", "_")}`, { defaultValue: tr }) }))}
        />
        <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontFamily: "monospace" }}>{d.trigger}</Text>
      </View>

      <Text style={[styles.section, { color: theme.colors.text }]}>{t("admin.automations.filter")}</Text>
      <Choice
        label={t("admin.automations.filterMediaType")}
        value={d.filterMediaType}
        onChange={(v) => set("filterMediaType", v)}
        options={[
          { value: "", label: t("admin.automations.anyMediaType") },
          { value: "movie", label: t("admin.automations.mediaMovie") },
          { value: "tv", label: t("admin.automations.mediaTv") },
          { value: "music", label: t("admin.automations.mediaMusic") },
        ]}
      />
      <Choice label={t("admin.automations.filterLibrary")} value={d.filterLibraryId} onChange={(v) => set("filterLibraryId", v)} options={libraryOptions} />
      <Choice label={t("admin.automations.filterUser")} value={d.filterUserId} onChange={(v) => set("filterUserId", v)} options={userOptions} />

      <View style={{ gap: 8 }} accessibilityRole="radiogroup" accessibilityLabel={t("admin.automations.action")}>
        {(["http", "webhook"] as const).map((a) => {
          const on = d.action === a;
          return (
            <Pressable
              key={a}
              onPress={() => set("action", a)}
              accessibilityRole="radio"
              accessibilityState={{ checked: on }}
              accessibilityLabel={t(`admin.automations.action_${a}`)}
              style={[styles.actionCard, { borderColor: on ? theme.colors.accent : theme.colors.border, backgroundColor: theme.colors.surfaceRaised, borderRadius: theme.radii.md }]}
            >
              <Text style={{ color: theme.colors.text, fontWeight: "600" }}>{t(`admin.automations.action_${a}`)}</Text>
              <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t(`admin.automations.action_${a}_hint`)}</Text>
            </Pressable>
          );
        })}
      </View>

      {d.action === "http" && (
        <Choice label={t("admin.automations.method")} value={d.method} onChange={(v) => set("method", v)} options={HTTP_METHODS.map((m) => ({ value: m, label: m }))} />
      )}
      <Field
        label={t("admin.automations.url")}
        value={d.url}
        onChangeText={(v) => set("url", v)}
        placeholder="http://10.0.0.20:7878/api/v3/movie"
        keyboardType="url"
      />
      <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.automations.urlHint")}</Text>
      <Pressable
        onPress={() => probeMut.mutate({ data: { url: d.url } })}
        disabled={!urlOrigin(d.url) || locked || probeMut.isPending}
        accessibilityRole="button"
        accessibilityLabel={t("admin.automations.check")}
        style={[styles.secondaryBtn, { borderColor: theme.colors.border, borderRadius: theme.radii.md, opacity: !urlOrigin(d.url) || locked ? 0.5 : 1 }]}
      >
        {probeMut.isPending ? <ActivityIndicator color={theme.colors.accent} /> : <Text style={{ color: theme.colors.text, fontWeight: "600" }}>{t("admin.automations.check")}</Text>}
      </Pressable>
      {checked && probe && <ProbePanel probe={probe} />}

      <Field
        label={t("admin.automations.headers")}
        value={d.headersText}
        onChangeText={(v) => set("headersText", v)}
        multiline
        placeholder="Accept: application/json"
      />

      {d.action === "http" ? (
        <>
          <Field
            label={t("admin.automations.body")}
            value={d.bodyTemplate}
            onChangeText={(v) => set("bodyTemplate", v)}
            onSelectionChange={(e) => setBodyCaret(e.nativeEvent.selection.start)}
            multiline
            placeholder={exampleBody(d.trigger)}
            style={{ fontFamily: "monospace", fontSize: 12, minHeight: 140 }}
          />
          <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.automations.bodyHint")}</Text>
          {d.bodyTemplate === "" && (
            <Pressable onPress={() => set("bodyTemplate", exampleBody(d.trigger))} accessibilityRole="button">
              <Text style={{ color: theme.colors.accent, fontSize: 12, textDecorationLine: "underline" }}>{t("admin.automations.bodyExample")}</Text>
            </Pressable>
          )}
          <View style={styles.chips} accessibilityLabel={t("admin.automations.variables")}>
            {variables.map((v) => (
              <Pressable key={v} onPress={() => addVariable(v)} accessibilityRole="button" accessibilityLabel={`{{${v}}}`} style={[styles.chip, { borderColor: theme.colors.border, backgroundColor: theme.colors.surfaceRaised }]}>
                <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontFamily: "monospace" }}>{`{{${v}}}`}</Text>
              </Pressable>
            ))}
          </View>

          <Text style={[styles.section, { color: theme.colors.text }]}>{t("admin.automations.key")}</Text>
          <Choice
            label={t("admin.automations.injectMode")}
            value={d.injectMode}
            onChange={(v) => set("injectMode", v as InjectMode)}
            options={[
              { value: "none", label: t("admin.automations.injectNone") },
              { value: "header", label: t("admin.automations.injectHeader") },
              { value: "query", label: t("admin.automations.injectQuery") },
            ]}
          />
          {d.injectMode !== "none" && (
            <>
              <Field label={t("admin.automations.injectName")} value={d.injectName} onChangeText={(v) => set("injectName", v)} placeholder={d.injectMode === "query" ? "apikey" : "X-Api-Key"} />
              <Field label={t("admin.automations.injectTemplate")} value={d.injectValueTemplate} onChangeText={(v) => set("injectValueTemplate", v)} />
              <Field label={t("admin.automations.secret")} value={d.secret} onChangeText={(v) => set("secret", v)} secureTextEntry placeholder={secretPlaceholder} />
            </>
          )}
        </>
      ) : (
        <Field label={t("admin.automations.signingSecret")} value={d.secret} onChangeText={(v) => set("secret", v)} secureTextEntry placeholder={secretPlaceholder} />
      )}

      <View style={styles.switchRow}>
        <Text style={{ color: theme.colors.text, fontSize: 15 }}>{t("admin.automations.enabled")}</Text>
        <Switch
          value={d.enabled}
          onValueChange={(v) => set("enabled", v)}
          accessibilityLabel={t("admin.automations.enabled")}
          trackColor={{ true: theme.colors.accent, false: theme.colors.surfaceRaised }}
        />
      </View>

      {preview && <PreviewPanel preview={preview} />}

      {!checked && <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.automations.checkFirst")}</Text>}
      <View style={{ flexDirection: "row", gap: 8 }}>
        <Pressable
          onPress={simulate}
          disabled={!urlOrigin(d.url) || previewMut.isPending}
          accessibilityRole="button"
          accessibilityLabel={t("admin.automations.preview")}
          style={[styles.secondaryBtn, { flex: 1, borderColor: theme.colors.border, borderRadius: theme.radii.md, opacity: !urlOrigin(d.url) ? 0.5 : 1 }]}
        >
          <Text style={{ color: theme.colors.text, fontWeight: "600" }}>{t("admin.automations.preview")}</Text>
        </Pressable>
        <Pressable
          onPress={submit}
          disabled={!canSave}
          accessibilityRole="button"
          accessibilityLabel={existing ? t("admin.automations.saveChanges") : t("admin.automations.create")}
          accessibilityHint={locked ? t("common.demo.locked") : undefined}
          style={[styles.primaryBtn, { flex: 1, backgroundColor: theme.colors.accent, borderRadius: theme.radii.md, opacity: canSave ? 1 : 0.5 }]}
        >
          {save.isPending ? (
            <ActivityIndicator color={theme.colors.onAccent} />
          ) : (
            <Text style={{ color: theme.colors.onAccent, fontWeight: "600" }}>{existing ? t("admin.automations.saveChanges") : t("admin.automations.create")}</Text>
          )}
        </Pressable>
      </View>
    </View>
  );
}

function ProbePanel({ probe }: { probe: V1AutomationTargetProbe }) {
  const theme = useTheme();
  const { t } = useTranslation();
  const lan = probe.network === "lan";
  return (
    <View style={[styles.panel, { backgroundColor: theme.colors.surfaceRaised, borderRadius: theme.radii.md }]} testID="automation-probe">
      <Text style={{ color: lan ? theme.colors.warning : theme.colors.text, fontSize: 12, fontWeight: "600" }}>
        {lan ? t("admin.automations.networkLan") : t("admin.automations.networkPublic")} · {probe.resolvedIp}
        {probe.dynamicResolution ? ` · ${t("admin.automations.dynamic")}` : ""}
      </Text>
      <Text style={{ color: probe.reachable ? theme.colors.success : theme.colors.error, fontSize: 12 }}>
        {probe.reachable ? t("admin.automations.reachable") : t("admin.automations.unreachable")}
      </Text>
      {lan && <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.automations.lanPinned", { ip: probe.resolvedIp })}</Text>}
      {lan && probe.plainHttp && <Text style={{ color: theme.colors.warning, fontSize: 12 }}>{t("admin.automations.plainHttpWarning")}</Text>}
      {probe.certSha256 && (
        <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
          {t("admin.automations.certKey")} <Text style={{ fontFamily: "monospace" }}>{probe.certSha256}</Text>
        </Text>
      )}
      {probe.error && <Text style={{ color: theme.colors.error, fontSize: 12 }}>{probe.error}</Text>}
    </View>
  );
}

function PreviewPanel({ preview }: { preview: V1AutomationPreview }) {
  const theme = useTheme();
  const { t } = useTranslation();
  const head = [`${preview.method ?? ""} ${preview.url ?? ""}`, ...(preview.headers ?? []).map((h) => `${h.name}: ${h.value}`)].join("\n");
  return (
    <View style={[styles.panel, { backgroundColor: theme.colors.surfaceRaised, borderRadius: theme.radii.md }]} testID="automation-preview">
      <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.automations.previewHint")}</Text>
      {preview.error ? (
        <Text style={{ color: theme.colors.error, fontSize: 12 }}>{preview.error}</Text>
      ) : (
        <Text selectable style={{ color: theme.colors.text, fontSize: 11, fontFamily: "monospace" }}>{preview.body ? `${head}\n\n${preview.body}` : head}</Text>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  label: { fontSize: 12, fontWeight: "600" },
  section: { fontSize: 14, fontWeight: "700", marginTop: 4 },
  input: { paddingHorizontal: 12, paddingVertical: 10, fontSize: 14 },
  multiline: { minHeight: 64, textAlignVertical: "top" },
  chips: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  chip: { borderWidth: 1, borderRadius: 14, paddingHorizontal: 10, paddingVertical: 5 },
  actionCard: { borderWidth: 1, padding: 12, gap: 2 },
  secondaryBtn: { borderWidth: 1, paddingVertical: 12, alignItems: "center", justifyContent: "center" },
  primaryBtn: { paddingVertical: 12, alignItems: "center", justifyContent: "center" },
  switchRow: { flexDirection: "row", alignItems: "center", justifyContent: "space-between" },
  panel: { padding: 12, gap: 4 },
});
