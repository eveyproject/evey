import { memo, useCallback, useEffect, useMemo, useState } from "react";
import { View, Text, FlatList, TextInput, Pressable, ActivityIndicator, ScrollView, Share, StyleSheet } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { Stack } from "expo-router";
import { useTranslation } from "react-i18next";
import { useInfiniteQuery } from "@tanstack/react-query";
import { eveyFetch, useUserServiceListUsers, useUserServiceListAllProfiles } from "@evey/api";
import { useMediaLabels } from "@evey/client";
import { useDemoStore, demoLocks } from "@evey/store";
import { useTheme } from "../../../src/providers/ThemeProvider";

// Mirrors frontend/apps/web/src/features/admin/logsClassify.ts. The search
// endpoint returns already-classified entries - this file only needs the
// shape and the filter vocabularies, not the client-side classifier (that
// only exists to classify the raw SSE live-tail lines, which mobile defers).
interface LogEntry {
  uid?: string;
  time: string;
  level: string;
  msg: string;
  component?: string;
  where: string;
  source: string;
  requestId?: string;
  traceId?: string;
  mediaId?: string;
  sessionId?: string;
  userId?: string;
  fields?: Record<string, unknown>;
  raw: string;
}

interface LogSearchResponse {
  entries: LogEntry[];
  total: number;
  scanned: number;
  truncated: boolean;
  // Total is a lower bound, older matches may remain (servers from 2026-10-21).
  hasMore?: boolean;
}

const LEVELS = ["ERROR", "WARN", "INFO", "DEBUG"] as const;
const WHERE_VALUES = [
  "player",
  "seek-index",
  "subtitle",
  "remux",
  "hw-detect",
  "intro",
  "trickplay",
  "qoe",
  "chromecast",
  "auth",
  "infra",
  "other",
] as const;
const SOURCE_VALUES = ["ffmpeg", "mkvgo", "qoe", "grpc", "client", "other"] as const;
const PAGE_SIZE = 50;

interface FilterParams {
  levels: string[];
  where: string;
  source: string;
  q: string;
  sessionId: string;
  userId: string;
  mediaId: string;
  showAccess: boolean;
}

function buildSearchQS(f: FilterParams, limit: number, offset: number): string {
  const p = new URLSearchParams();
  if (f.levels.length) p.set("level", f.levels.join(","));
  if (f.where) p.set("where", f.where);
  if (f.source) p.set("source", f.source);
  if (f.q) p.set("q", f.q);
  if (f.sessionId) p.set("session_id", f.sessionId);
  if (f.userId) p.set("user_id", f.userId);
  // A title or an id: the server resolves a title (Meilisearch, then
  // everything under the item found, a series' episodes).
  if (f.mediaId) p.set("media", f.mediaId);
  // Successful gRPC access lines (heartbeats, polls) are four lines in five
  // on a live server and bury what the operator is looking for. Hidden unless
  // the grpc source is picked, or the access-log toggle asks for them.
  if (f.source !== "grpc" && !f.showAccess) p.set("hide_access", "1");
  p.set("limit", String(limit));
  p.set("offset", String(offset));
  return p.toString();
}

function fmtTime(iso: string): string {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString(undefined, { hour12: false }) + "." + String(d.getMilliseconds()).padStart(3, "0");
}

function levelColor(theme: ReturnType<typeof useTheme>, level: string): string {
  switch (level) {
    case "ERROR":
      return theme.colors.error;
    case "WARN":
      return theme.colors.warning;
    case "INFO":
      return theme.colors.info;
    default:
      return theme.colors.textMuted;
  }
}

function Chip({
  label,
  active,
  onPress,
  theme,
}: {
  label: string;
  active: boolean;
  onPress: () => void;
  theme: ReturnType<typeof useTheme>;
}) {
  return (
    <Pressable
      onPress={onPress}
      style={[
        styles.chip,
        { backgroundColor: active ? theme.colors.accent : theme.colors.surfaceRaised, borderRadius: theme.radii.md },
      ]}
    >
      <Text style={{ color: active ? theme.colors.onAccent : theme.colors.textMuted, fontSize: 12, fontWeight: "600" }}>
        {label}
      </Text>
    </Pressable>
  );
}

const LogRow = memo(function LogRow({
  entry,
  theme,
  t,
  names,
}: {
  entry: LogEntry;
  theme: ReturnType<typeof useTheme>;
  t: ReturnType<typeof useTranslation>["t"];
  names: Map<string, string>;
}) {
  const [open, setOpen] = useState(false);
  // Named only once the row is opened: that is when the ids show, and a long
  // list then costs no lookup (same resolver as the web explorer).
  const mediaLabels = useMediaLabels(open && entry.mediaId ? [entry.mediaId] : []);

  const copy = useCallback(() => {
    void Share.share({ message: entry.raw });
  }, [entry.raw]);

  const ids: Array<[string, string | undefined]> = [
    ["media", entry.mediaId],
    ["session", entry.sessionId],
    ["user", entry.userId],
  ];

  return (
    <View style={[styles.row, { borderColor: theme.colors.border, borderLeftColor: levelColor(theme, entry.level), backgroundColor: theme.colors.surface }]}>
      <Pressable onPress={() => setOpen((v) => !v)} style={styles.rowHeader}>
        <Ionicons
          name={open ? "chevron-down" : "chevron-forward"}
          size={14}
          color={theme.colors.textMuted}
          style={{ marginTop: 2 }}
        />
        <Text style={{ color: theme.colors.textMuted, fontSize: 10, fontFamily: "monospace" }}>{fmtTime(entry.time)}</Text>
        <View style={[styles.badge, { backgroundColor: levelColor(theme, entry.level) + "22" }]}>
          <Text style={{ color: levelColor(theme, entry.level), fontSize: 10, fontWeight: "700" }}>{entry.level || "?"}</Text>
        </View>
        <View style={[styles.badge, { backgroundColor: theme.colors.bg }]}>
          <Text style={{ color: theme.colors.textMuted, fontSize: 10 }}>{entry.where}</Text>
        </View>
        <Text style={{ color: theme.colors.text, fontSize: 13, flex: 1 }} numberOfLines={open ? undefined : 1}>
          {entry.msg}
        </Text>
      </Pressable>
      {open && (
        <View style={{ paddingLeft: 26, paddingRight: 8, paddingBottom: 10, gap: 6 }}>
          {(entry.component || ids.some(([, v]) => v) || entry.requestId) && (
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 10 }}>
              {entry.component ? (
                <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>component: {entry.component}</Text>
              ) : null}
              {ids.map(([k, v]) => {
                if (!v) return null;
                // Resolve user and media ids to a human name when known; the id
                // stays visible in parens so it's still greppable/copyable.
                const name = k === "user" ? names.get(v) : k === "media" ? mediaLabels.get(v)?.label : undefined;
                return (
                  <Text key={k} style={{ color: theme.colors.textMuted, fontSize: 11 }}>
                    {k}: {name ? `${name} (${v})` : v}
                  </Text>
                );
              })}
              {entry.requestId ? (
                <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>request_id: {entry.requestId}</Text>
              ) : null}
            </View>
          )}
          {entry.fields && Object.keys(entry.fields).length > 0 && (
            <View style={{ gap: 2 }}>
              {Object.entries(entry.fields).map(([k, v]) => (
                <Text key={k} style={{ color: theme.colors.text, fontSize: 11, fontFamily: "monospace" }}>
                  <Text style={{ color: theme.colors.accent }}>{k}</Text> {typeof v === "string" ? v : JSON.stringify(v)}
                </Text>
              ))}
            </View>
          )}
          <Pressable onPress={copy} style={{ flexDirection: "row", alignItems: "center", gap: 4, alignSelf: "flex-start" }}>
            <Ionicons name="copy-outline" size={13} color={theme.colors.textMuted} />
            <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>{t("admin.logs.copyRaw")}</Text>
          </Pressable>
        </View>
      )}
    </View>
  );
});

// The demo refuses every log route (host logs carry other visitors' addresses
// even after redaction): say so instead of asking and showing a load failure,
// as the web does.
export default function AdminLogsScreen() {
  const demo = useDemoStore((s) => demoLocks(s, "GET /api/v1/admin/logs") || demoLocks(s, "GET /api/v1/admin/logs/search"));
  return demo ? <DemoLockedLogs /> : <AdminLogsContent />;
}

function DemoLockedLogs() {
  const theme = useTheme();
  const { t } = useTranslation();
  return (
    <View style={{ flex: 1, backgroundColor: theme.colors.bg, alignItems: "center", justifyContent: "center", padding: 24 }} testID="logs-demo-locked">
      <Stack.Screen options={{ headerShown: true, title: t("admin.logs.title"), headerStyle: { backgroundColor: theme.colors.surface }, headerTintColor: theme.colors.text }} />
      <Ionicons name="document-text-outline" size={48} color={theme.colors.textMuted} />
      <Text style={{ color: theme.colors.text, fontSize: 16, fontWeight: "600", marginTop: 12, textAlign: "center" }}>{t("errors.demo.locked")}</Text>
      <Text style={{ color: theme.colors.textMuted, fontSize: 13, marginTop: 6, textAlign: "center" }}>{t("common.demo.banner")}</Text>
    </View>
  );
}

function AdminLogsContent() {
  const theme = useTheme();
  const { t } = useTranslation();

  const [levels, setLevels] = useState<string[]>([]);
  const [where, setWhere] = useState("");
  const [source, setSource] = useState("");
  const [qInput, setQInput] = useState("");
  const [q, setQ] = useState("");
  const [sessionId, setSessionId] = useState("");
  const [userId, setUserId] = useState("");
  const [mediaId, setMediaId] = useState("");
  const [showAccess, setShowAccess] = useState(false);
  const [showAdvanced, setShowAdvanced] = useState(false);

  // Debounce the free-text box so we don't refetch on every keystroke.
  useEffect(() => {
    const id = setTimeout(() => setQ(qInput.trim()), 300);
    return () => clearTimeout(id);
  }, [qInput]);

  const filters: FilterParams = useMemo(
    () => ({ levels, where, source, q, sessionId: sessionId.trim(), userId: userId.trim(), mediaId: mediaId.trim(), showAccess }),
    [levels, where, source, q, sessionId, userId, mediaId, showAccess],
  );

  // Live tail: RN has no EventSource, so the newest page is polled instead of
  // streamed from /logs/stream - functionally the same auto-updating tail
  // (new lines land at offset 0). Off by default; only refetches loaded pages.
  const [live, setLive] = useState(false);

  const { data, isLoading, isRefetching, isError, refetch, fetchNextPage, hasNextPage, isFetchingNextPage } = useInfiniteQuery({
    queryKey: ["admin-logs-search", filters],
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) =>
      eveyFetch<LogSearchResponse>({
        url: `/api/v1/admin/logs/search?${buildSearchQS(filters, PAGE_SIZE, pageParam)}`,
        method: "GET",
        signal,
        // An older server answered a search that matched nothing with entries: null.
      }).then((res) => ({ ...res, entries: res.entries ?? [] })),
    getNextPageParam: (last, all) => {
      if (last.entries.length === 0) return undefined;
      const fetched = all.reduce((n, p) => n + p.entries.length, 0);
      return last.hasMore || fetched < last.total ? fetched : undefined;
    },
    refetchInterval: live ? 2500 : false,
    refetchIntervalInBackground: false,
  });

  const entries = useMemo(
    () =>
      data?.pages.flatMap((p, pageIdx) =>
        p.entries.map((e, rowIdx) => (e.uid ? e : { ...e, uid: `page-${pageIdx}-${rowIdx}` })),
      ) ?? [],
    [data],
  );
  // The last page knows the most: each scan counts further than the one before.
  const lastPage = data?.pages[data.pages.length - 1];
  const total = lastPage?.total ?? 0;
  const hasMore = lastPage?.hasMore ?? false;
  const truncated = lastPage?.truncated ?? false;

  const toggleLevel = useCallback((l: string) => {
    setLevels((prev) => (prev.includes(l) ? prev.filter((x) => x !== l) : [...prev, l]));
  }, []);

  const loadMore = useCallback(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, fetchNextPage]);

  // Resolve user/profile ids in log rows to names (mirror web buildIdentityIndex).
  const { data: usersData } = useUserServiceListUsers();
  const { data: profilesData } = useUserServiceListAllProfiles();
  const identityById = useMemo(() => {
    const m = new Map<string, string>();
    for (const u of usersData?.users ?? []) if (u.id) m.set(u.id, u.username ?? u.id);
    for (const p of profilesData?.profiles ?? []) if (p.id) m.set(p.id, p.name ?? p.id);
    return m;
  }, [usersData, profilesData]);

  const renderItem = useCallback(({ item }: { item: LogEntry }) => <LogRow entry={item} theme={theme} t={t} names={identityById} />, [theme, t, identityById]);

  return (
    <View style={{ flex: 1, backgroundColor: theme.colors.bg }}>
      <Stack.Screen
        options={{
          headerShown: true,
          title: t("admin.logs.title"),
          headerStyle: { backgroundColor: theme.colors.surface },
          headerTintColor: theme.colors.text,
        }}
      />

      <FlatList
        data={entries}
        keyExtractor={(e, index) => e.uid ?? String(index)}
        renderItem={renderItem}
        onEndReached={loadMore}
        onEndReachedThreshold={0.5}
        refreshing={isLoading || isRefetching}
        onRefresh={refetch}
        contentContainerStyle={{ padding: 12, gap: 6 }}
        ListHeaderComponent={
          <View style={{ gap: 10, marginBottom: 10 }}>
            <View style={[styles.searchBox, { backgroundColor: theme.colors.surfaceRaised, borderColor: theme.colors.border, borderRadius: theme.radii.md }]}>
              <Ionicons name="search-outline" size={16} color={theme.colors.textMuted} />
              <TextInput
                value={qInput}
                onChangeText={setQInput}
                placeholder={t("admin.logs.searchPlaceholder")}
                placeholderTextColor={theme.colors.textMuted}
                style={{ flex: 1, color: theme.colors.text, fontSize: 14, paddingVertical: 8 }}
                autoCapitalize="none"
                autoCorrect={false}
              />
            </View>

            <View style={{ gap: 6 }}>
              <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontWeight: "600" }}>{t("admin.logs.level.label")}</Text>
              <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 8 }}>
                {LEVELS.map((l) => (
                  <Chip key={l} label={l} active={levels.includes(l)} onPress={() => toggleLevel(l)} theme={theme} />
                ))}
              </ScrollView>
            </View>

            <View style={{ gap: 6 }}>
              <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontWeight: "600" }}>{t("admin.logs.where.label")}</Text>
              <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 8 }}>
                <Chip label={t("admin.logs.where.all")} active={where === ""} onPress={() => setWhere("")} theme={theme} />
                {WHERE_VALUES.map((w) => (
                  <Chip key={w} label={t(`admin.logs.where.${w}`)} active={where === w} onPress={() => setWhere(w)} theme={theme} />
                ))}
              </ScrollView>
            </View>

            <View style={{ gap: 6 }}>
              <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontWeight: "600" }}>{t("admin.logs.source.label")}</Text>
              <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 8 }}>
                <Chip label={t("admin.logs.source.all")} active={source === ""} onPress={() => setSource("")} theme={theme} />
                {SOURCE_VALUES.map((s) => (
                  <Chip key={s} label={t(`admin.logs.source.${s}`)} active={source === s} onPress={() => setSource(s)} theme={theme} />
                ))}
              </ScrollView>
            </View>

            <Pressable onPress={() => setShowAdvanced((v) => !v)} style={{ flexDirection: "row", alignItems: "center", gap: 6, alignSelf: "flex-start" }}>
              <Ionicons name="options-outline" size={14} color={theme.colors.textMuted} />
              <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t("admin.logs.advanced")}</Text>
            </Pressable>

            {showAdvanced && (
              <View style={{ gap: 8 }}>
                {[
                  { label: t("admin.logs.sessionId"), value: sessionId, onChangeText: setSessionId, placeholder: "ps-..." },
                  { label: t("admin.logs.userId"), value: userId, onChangeText: setUserId, placeholder: "usr-..." },
                  { label: t("admin.logs.mediaId"), value: mediaId, onChangeText: setMediaId, placeholder: "Dune, 1b32b3f8-..." },
                ].map((f) => (
                  <View key={f.label} style={{ gap: 4 }}>
                    <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>{f.label}</Text>
                    <TextInput
                      value={f.value}
                      onChangeText={f.onChangeText}
                      placeholder={f.placeholder}
                      placeholderTextColor={theme.colors.textMuted}
                      autoCapitalize="none"
                      autoCorrect={false}
                      style={[
                        styles.input,
                        { backgroundColor: theme.colors.surfaceRaised, borderColor: theme.colors.border, borderRadius: theme.radii.sm, color: theme.colors.text },
                      ]}
                    />
                  </View>
                ))}
              </View>
            )}

            <Pressable
              onPress={() => setLive((v) => !v)}
              style={[styles.notice, { backgroundColor: live ? theme.colors.accent + "22" : theme.colors.surfaceRaised, borderRadius: theme.radii.sm }]}
              accessibilityRole="button"
              accessibilityState={{ selected: live }}
            >
              <Ionicons name={live ? "radio" : "radio-outline"} size={14} color={live ? theme.colors.accent : theme.colors.textMuted} />
              <Text style={{ color: live ? theme.colors.accent : theme.colors.textMuted, fontSize: 12, flex: 1, fontWeight: live ? "600" : "400" }}>
                {live ? t("admin.logs.liveOn", "Live tail on - newest lines auto-refresh") : t("admin.logs.live", "Live tail")}
              </Text>
              {live ? <ActivityIndicator size="small" color={theme.colors.accent} /> : null}
            </Pressable>

            <Pressable
              onPress={() => setShowAccess((v) => !v)}
              style={[styles.notice, { backgroundColor: showAccess ? theme.colors.accent + "22" : theme.colors.surfaceRaised, borderRadius: theme.radii.sm }]}
              accessibilityRole="button"
              accessibilityState={{ selected: showAccess }}
            >
              <Ionicons name={showAccess ? "eye" : "eye-off-outline"} size={14} color={showAccess ? theme.colors.accent : theme.colors.textMuted} />
              <Text style={{ color: showAccess ? theme.colors.accent : theme.colors.textMuted, fontSize: 12, flex: 1, fontWeight: showAccess ? "600" : "400" }}>
                {t("admin.logs.accessLog", "Show access log lines")}
              </Text>
            </Pressable>

            <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
              <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>{t(hasMore ? "admin.logs.resultCountAtLeast" : "admin.logs.resultCount", { count: total })}</Text>
              {truncated && (
                <View style={{ flexDirection: "row", alignItems: "center", gap: 4 }}>
                  <Ionicons name="alert-circle-outline" size={13} color={theme.colors.warning} />
                  <Text style={{ color: theme.colors.warning, fontSize: 11 }}>{t("admin.logs.truncated")}</Text>
                </View>
              )}
            </View>
          </View>
        }
        ListFooterComponent={isFetchingNextPage ? <ActivityIndicator color={theme.colors.accent} style={{ paddingVertical: 16 }} /> : undefined}
        ListEmptyComponent={
          isLoading ? undefined : isError ? (
            <View style={{ alignItems: "center", paddingTop: 40 }}>
              <Ionicons name="alert-circle-outline" size={40} color={theme.colors.error} />
              <Text style={{ color: theme.colors.textMuted, marginTop: 8 }}>{t("admin.logs.error")}</Text>
            </View>
          ) : (
            <View style={{ alignItems: "center", paddingTop: 40 }}>
              <Ionicons name="document-text-outline" size={40} color={theme.colors.textMuted} />
              <Text style={{ color: theme.colors.textMuted, marginTop: 8 }}>{t("admin.logs.empty")}</Text>
            </View>
          )
        }
      />
    </View>
  );
}

const styles = StyleSheet.create({
  row: { borderWidth: StyleSheet.hairlineWidth, borderLeftWidth: 3, overflow: "hidden" },
  rowHeader: { flexDirection: "row", alignItems: "flex-start", gap: 8, padding: 10 },
  badge: { paddingHorizontal: 6, paddingVertical: 2, borderRadius: 4 },
  chip: { paddingHorizontal: 12, paddingVertical: 7 },
  searchBox: { flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 10, borderWidth: StyleSheet.hairlineWidth },
  input: { paddingHorizontal: 10, paddingVertical: 8, fontSize: 13, borderWidth: StyleSheet.hairlineWidth },
  notice: { flexDirection: "row", alignItems: "center", gap: 8, padding: 10 },
});
