import { View, Text, ScrollView, RefreshControl, Pressable, StyleSheet } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { Stack } from "expo-router";
import { useState, useCallback, useRef, useEffect } from "react";
import { useTranslation } from "react-i18next";
import { LineChart } from "react-native-gifted-charts";
import { useQuery } from "@tanstack/react-query";
import {
  useAdminSystemServiceGetDashboard,
  useAdminSystemServiceGetSystemInfo,
  eveyFetch,
} from "@evey/api";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { ScreenFrame } from "../../../src/components/ScreenFrame";
import { BackgroundTasksPanel } from "../../../src/components/admin/BackgroundTasksPanel";
import { DiskIOList } from "../../../src/components/admin/DiskIO";
import { SystemTrends } from "../../../src/components/admin/SystemTrends";
import { formatBytes } from "@evey/api";
import { DIAGNOSTIC_LOCK_KEY, videoCapacityTable } from "@evey/client";
import { demoLocks, useDemoStore } from "@evey/store";
import { DiagnosticExportModal } from "../../../src/components/admin/DiagnosticExportModal";

const HISTORY_SIZE = 30;

// /api/v1/admin/system/metrics: the finer facts under the two percentages
// (mirror web system-health LoadCard/ProcessCard/ForksCard).
interface SystemMetrics {
  load: { avg1: number; avg5: number; avg15: number; known: boolean; cpus: number; cpuBudget: number };
  memory: { totalBytes: number; availableBytes: number; budgetBytes: number };
  process: { rssBytes: number; heapInUseBytes: number; heapSysBytes: number; goroutines: number; gcCount: number; gcPauseTotalNs: number };
  forks: { count: number; rssBytes: number; cpuPercent: number; byClass: { class: string; count: number; rssBytes: number; cpuPercent: number }[] };
}

function formatUptime(seconds?: string): string {
  if (!seconds) return "-";
  const s = parseInt(seconds, 10);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}d ${h}h ${m}m`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s % 60}s`;
  return `${s}s`;
}

function formatBps(bps: number): string {
  if (bps >= 1e9) return `${(bps / 1e9).toFixed(2)} Gbps`;
  if (bps >= 1e6) return `${(bps / 1e6).toFixed(1)} Mbps`;
  if (bps >= 1e3) return `${(bps / 1e3).toFixed(0)} kbps`;
  return `${Math.max(0, bps)} bps`;
}

function getUsageColor(pct: number, theme: { colors: { error: string; warning: string; success: string } }): string {
  if (pct > 85) return theme.colors.error;
  if (pct > 70) return theme.colors.warning;
  return theme.colors.success;
}

function ProgressBar({ pct, color }: { pct: number; color: string }) {
  return (
    <View style={[styles.progressTrack, { backgroundColor: color + "33" }]}>
      <View style={[styles.progressFill, { width: `${Math.min(100, pct)}%`, backgroundColor: color }]} />
    </View>
  );
}

// As wide as its card, whatever the rail, the insets and the rotation leave.
function Sparkline({ data, color, maxValue }: { data: { value: number }[]; color: string; maxValue?: number }) {
  const [width, setWidth] = useState(0);
  return (
    <View style={{ minHeight: 50 }} onLayout={(e) => setWidth(e.nativeEvent.layout.width)}>
      {width > 0 && (
        <LineChart
          data={data}
          width={width}
          height={50}
          spacing={width / (data.length - 1)}
          initialSpacing={0}
          endSpacing={0}
          yAxisLabelWidth={0}
          disableScroll
          hideDataPoints
          hideYAxisText
          hideAxesAndRules
          color={color}
          thickness={2}
          curved
          maxValue={maxValue}
          areaChart
          startFillColor={color}
          endFillColor="transparent"
          startOpacity={0.3}
          endOpacity={0}
          isAnimated={false}
        />
      )}
    </View>
  );
}

export default function SystemHealthScreen() {
  const theme = useTheme();
  const { t } = useTranslation();
  const [refreshing, setRefreshing] = useState(false);
  const [serverInfoOpen, setServerInfoOpen] = useState(false);
  const [diagnosticOpen, setDiagnosticOpen] = useState(false);
  const diagnosticLocked = useDemoStore((s) => demoLocks(s, DIAGNOSTIC_LOCK_KEY));

  const { data: dashboard, refetch: refetchDash } = useAdminSystemServiceGetDashboard({
    query: { refetchInterval: 5_000, refetchIntervalInBackground: false },
  });
  const { data: sysInfo, refetch: refetchSys } = useAdminSystemServiceGetSystemInfo();
  const capacityTable = videoCapacityTable(sysInfo?.videoSessions?.pools);
  const { data: metrics, refetch: refetchMetrics } = useQuery<SystemMetrics>({
    queryKey: ["/api/v1/admin/system/metrics"],
    queryFn: () => eveyFetch<SystemMetrics>({ url: "/api/v1/admin/system/metrics", method: "GET" }),
    refetchInterval: 5_000,
    refetchIntervalInBackground: false,
  });

  const onRefresh = useCallback(async () => {
    setRefreshing(true);
    await Promise.all([refetchDash(), refetchSys(), refetchMetrics()]);
    setRefreshing(false);
  }, [refetchDash, refetchSys, refetchMetrics]);

  const cpuPct = Math.min(100, Math.max(0, dashboard?.cpuPercent ?? 0));
  const memPct = Math.min(100, Math.max(0, dashboard?.memoryPercent ?? 0));

  const cpuHistory = useRef<number[]>([]);
  const memHistory = useRef<number[]>([]);
  const bwHistory = useRef<number[]>([]);
  const streamingBps = Number(dashboard?.streamingBps ?? -1);
  useEffect(() => {
    cpuHistory.current = [...cpuHistory.current.slice(-(HISTORY_SIZE - 1)), cpuPct];
    memHistory.current = [...memHistory.current.slice(-(HISTORY_SIZE - 1)), memPct];
    bwHistory.current = [...bwHistory.current.slice(-(HISTORY_SIZE - 1)), Math.max(0, streamingBps)];
  }, [cpuPct, memPct, streamingBps]);

  const cpuData = cpuHistory.current.map((v) => ({ value: v }));
  const memData = memHistory.current.map((v) => ({ value: v }));
  const bwData = bwHistory.current.map((v) => ({ value: v }));

  const serverInfoRows = [
    { label: t("admin.dashboard.version", "Version"), value: sysInfo?.version },
    { label: t("admin.dashboard.os", "OS"), value: sysInfo?.os ? `${sysInfo.os}/${sysInfo.arch}` : undefined },
    { label: "Go", value: sysInfo?.goVersion },
    { label: t("admin.dashboard.ffmpeg", "FFmpeg"), value: sysInfo?.ffmpegVersion },
    { label: t("admin.dashboard.uptime", "Uptime"), value: formatUptime(sysInfo?.uptimeSeconds) },
    { label: t("admin.systemHealth.serverId", "Server ID"), value: sysInfo?.serverId },
  ];

  return (
    <ScreenFrame rail>
      <ScrollView
        style={{ flex: 1, backgroundColor: theme.colors.bg }}
        contentContainerStyle={{ paddingBottom: 40 }}
        refreshControl={<RefreshControl refreshing={refreshing} onRefresh={onRefresh} tintColor={theme.colors.accent} />}
      >
        <Stack.Screen
          options={{
            headerShown: true,
            title: t("admin.systemHealth.title"),
            headerStyle: { backgroundColor: theme.colors.surface },
            headerTintColor: theme.colors.text,
          }}
        />

        {/* First on the page, as in the web header: the file a bug report asks for. */}
        <Pressable
          onPress={() => setDiagnosticOpen(true)}
          disabled={diagnosticLocked}
          accessibilityRole="button"
          accessibilityState={{ disabled: diagnosticLocked }}
          style={[styles.diagnosticButton, { borderColor: theme.colors.border, borderRadius: theme.radii.md, opacity: diagnosticLocked ? 0.5 : 1 }]}
        >
          <Ionicons name="document-text-outline" size={18} color={theme.colors.text} />
          <Text style={{ color: theme.colors.text, fontSize: 14, fontWeight: "600" }}>{t("admin.systemHealth.diagnostic.button")}</Text>
        </Pressable>

        {/* Metrics */}
        <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
          {t("admin.systemHealth.cpuUsage")} / {t("admin.systemHealth.memoryUsage")}
        </Text>
        <View style={[styles.card, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md, marginHorizontal: 16 }]}>
          <View style={styles.metricRow}>
            <Text style={{ color: theme.colors.textMuted, fontSize: 13 }}>{t("admin.systemHealth.cpuUsage")}</Text>
            <Text style={{ color: getUsageColor(cpuPct, theme), fontSize: 13, fontWeight: "700" }}>{cpuPct.toFixed(1)}%</Text>
          </View>
          <ProgressBar pct={cpuPct} color={getUsageColor(cpuPct, theme)} />
          <Text style={{ color: theme.colors.textMuted, fontSize: 11, marginTop: 4 }}>
            {t("admin.systemHealth.iowaitSub", { percent: (dashboard?.iowaitPercent ?? 0).toFixed(1) })}
          </Text>
          {cpuData.length > 1 && (
            <View style={{ marginTop: 8 }}>
              <Sparkline data={cpuData} color={getUsageColor(cpuPct, theme)} maxValue={100} />
            </View>
          )}

          <View style={[styles.metricRow, { marginTop: 16 }]}>
            <Text style={{ color: theme.colors.textMuted, fontSize: 13 }}>{t("admin.systemHealth.memoryUsage")}</Text>
            <Text style={{ color: getUsageColor(memPct, theme), fontSize: 13, fontWeight: "700" }}>{memPct.toFixed(1)}%</Text>
          </View>
          <ProgressBar pct={memPct} color={getUsageColor(memPct, theme)} />
          {memData.length > 1 && (
            <View style={{ marginTop: 8 }}>
              <Sparkline data={memData} color={getUsageColor(memPct, theme)} maxValue={100} />
            </View>
          )}
        </View>

        {/* Bandwidth */}
        <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
          {t("admin.systemHealth.bandwidth")}
        </Text>
        <View style={[styles.card, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md, marginHorizontal: 16 }]}>
          <View style={styles.metricRow}>
            <Text style={{ color: theme.colors.textMuted, fontSize: 13 }}>{t("admin.systemHealth.bandwidth")}</Text>
            <Text style={{ color: theme.colors.text, fontSize: 13, fontWeight: "700" }}>
              {streamingBps >= 0 ? formatBps(streamingBps) : "-"}
            </Text>
          </View>
          {bwData.length > 1 && (
            <View style={{ marginTop: 8 }}>
              <Sparkline data={bwData} color={theme.colors.accent} />
            </View>
          )}
          <View style={[styles.metricRow, { marginTop: 8 }]}>
            <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
              {t("admin.systemHealth.bandwidthTheoretical", { rate: formatBps(Number(dashboard?.activeSessionsBps ?? 0)) })}
            </Text>
          </View>
          <View style={styles.metricRow}>
            <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
              {t("admin.systemHealth.bandwidthServed", { size: formatBytes(dashboard?.streamingBytesTotal) })}
            </Text>
          </View>
        </View>

        {/* System metrics: the finer facts under the two percentages (mirror web
            LoadCard/ProcessCard/ForksCard). Replaces the old activity grid, which
            duplicated the dashboard. */}
        {metrics && (
          <>
            <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
              {t("admin.systemHealth.metricsSection", "System")}
            </Text>
            <View style={{ marginHorizontal: 16, gap: 8 }}>
              {(() => {
                const budget = metrics.load.cpuBudget > 0 ? metrics.load.cpuBudget : metrics.load.cpus;
                const loadPct = budget > 0 ? (metrics.load.avg1 / budget) * 100 : 0;
                return (
                  <View style={[styles.fineCard, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}>
                    <View style={styles.fineHead}>
                      <Text style={styles.fineTitle}>{t("admin.systemHealth.load")}</Text>
                      <Text style={{ fontSize: 18, fontWeight: "700", color: metrics.load.known ? getUsageColor(loadPct, theme) : theme.colors.textMuted }}>
                        {metrics.load.known ? `${metrics.load.avg1.toFixed(2)} / ${metrics.load.avg5.toFixed(2)} / ${metrics.load.avg15.toFixed(2)}` : "-"}
                      </Text>
                    </View>
                    <Text style={styles.fineLine}>{t("admin.systemHealth.loadCpus", { budget })}</Text>
                  </View>
                );
              })()}

              <View style={[styles.fineCard, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}>
                <View style={styles.fineHead}>
                  <Text style={styles.fineTitle}>{t("admin.systemHealth.process")}</Text>
                  <Text style={{ fontSize: 18, fontWeight: "700", color: theme.colors.text }}>{formatBytes(metrics.process.rssBytes)}</Text>
                </View>
                <Text style={styles.fineLine}>
                  {t("admin.systemHealth.heap", { size: formatBytes(metrics.process.heapInUseBytes) })} · {t("admin.systemHealth.goroutines", { count: metrics.process.goroutines })}
                </Text>
                <Text style={styles.fineLine}>{t("admin.systemHealth.gcCount", { count: metrics.process.gcCount })}</Text>
              </View>

              <View style={[styles.fineCard, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}>
                <View style={styles.fineHead}>
                  <Text style={styles.fineTitle}>{t("admin.systemHealth.forks")}</Text>
                  <Text style={{ fontSize: 18, fontWeight: "700", color: theme.colors.text }}>
                    {metrics.forks.count === 0 ? "0" : t("admin.systemHealth.forksLine", { count: metrics.forks.count, memory: formatBytes(metrics.forks.rssBytes), cpu: Math.round(metrics.forks.cpuPercent) })}
                  </Text>
                </View>
                {metrics.forks.count === 0 ? (
                  <Text style={styles.fineLine}>{t("admin.systemHealth.forksNone")}</Text>
                ) : (
                  metrics.forks.byClass.map((g) => (
                    <Text key={g.class} style={styles.fineLine}>
                      {t(`admin.systemHealth.forkClass.${g.class}`, g.class)}: {t("admin.systemHealth.forksLine", { count: g.count, memory: formatBytes(g.rssBytes), cpu: Math.round(g.cpuPercent) })}
                    </Text>
                  ))
                )}
              </View>
            </View>
          </>
        )}

        {/* The machine's disks, the wait first (mirror web DiskIOList). */}
        {dashboard?.disks && dashboard.disks.length > 0 && (
          <>
            <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
              {t("admin.systemHealth.disksSection")}
            </Text>
            <View style={{ marginHorizontal: 16 }}>
              <DiskIOList
                disks={dashboard.disks}
                idleAwaitMs={dashboard.idleDiskAwaitMs}
                saturationAwaitMs={dashboard.saturationAwaitMs}
                iowaitPercent={dashboard.iowaitPercent}
                theme={theme}
              />
            </View>
          </>
        )}

        {/* The sampled history, 24 h / 7 d / 30 d (mirror web SystemTrends). */}
        <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
          {t("admin.systemHealth.trendsSection")}
        </Text>
        <SystemTrends theme={theme} />

        {/* Background tasks, with how far each one and the whole library are */}
        <View style={{ marginHorizontal: 16, marginTop: 20 }}>
          <BackgroundTasksPanel theme={theme} showCoverage />
        </View>

        {/* Storage */}
        {dashboard?.storage && dashboard.storage.length > 0 && (
          <>
            <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
              {t("admin.systemHealth.storage")}
            </Text>
            <View style={{ marginHorizontal: 16, gap: 8 }}>
              {dashboard.storage.map((s, i) => {
                const used = parseInt(s.usedBytes ?? "0");
                const total = parseInt(s.totalBytes ?? "1");
                const pct = total > 0 ? Math.round((used / total) * 100) : 0;
                const color = getUsageColor(pct, theme);
                // One card per physical disk. When several libraries live on the same
                // drive the backend groups them, so list every path sharing this disk.
                const displayPaths = s.paths && s.paths.length > 0 ? s.paths : [s.path ?? ""];
                return (
                  <View key={i} style={[styles.card, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}>
                    <View style={styles.metricRow}>
                      <View style={{ flex: 1, gap: 2 }}>
                        {displayPaths.map((p) => (
                          <Text key={p} style={{ color: theme.colors.text, fontSize: 13, fontFamily: "monospace" }} numberOfLines={1}>{p}</Text>
                        ))}
                      </View>
                      <Text style={{ color, fontSize: 13, fontWeight: "700" }}>{pct}%</Text>
                    </View>
                    <ProgressBar pct={pct} color={color} />
                    <View style={[styles.metricRow, { marginTop: 6, flexWrap: "wrap", columnGap: 12, rowGap: 2 }]}>
                      <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
                        {t("admin.systemHealth.used", { size: formatBytes(s.usedBytes) })}
                      </Text>
                      <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
                        {t("admin.systemHealth.free", { size: formatBytes(s.freeBytes) })}
                      </Text>
                      <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
                        {t("admin.systemHealth.total", { size: formatBytes(s.totalBytes) })}
                      </Text>
                    </View>
                  </View>
                );
              })}
            </View>
          </>
        )}

        {/* Video Transcode Capacity */}
        {sysInfo?.videoSessions && (
          <>
            <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
              {t("admin.systemHealth.videoCapacitySection")}
            </Text>
            <View style={[styles.card, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md, marginHorizontal: 16, gap: 6 }]}>
              <View style={styles.metricRow}>
                <Text style={{ color: theme.colors.textMuted, fontSize: 13, flexShrink: 1 }}>{t("admin.systemHealth.videoCapacityTitle")}</Text>
                <Text style={{ color: theme.colors.text, fontSize: 15, fontWeight: "700" }}>
                  {t("admin.systemHealth.videoCapacityRatio", {
                    active: sysInfo.videoSessions.active ?? 0,
                    limit: sysInfo.videoSessions.effectiveLimit ?? 0,
                  })}
                </Text>
              </View>
              {(sysInfo.videoSessions.effectiveLimit ?? 0) < (sysInfo.videoSessions.autoCapacity ?? 0) && (
                <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
                  {t("admin.systemHealth.videoCapacityAutoNote", { auto: sysInfo.videoSessions.autoCapacity ?? 0 })}
                </Text>
              )}
              {capacityTable.columns.length > 0 ? (
                <View style={{ gap: 4 }} testID="video-capacity-table">
                  <View style={styles.capacityRow}>
                    <Text style={{ width: 56, color: theme.colors.textMuted, fontSize: 11 }}>
                      {t("admin.systemHealth.videoCapacityOutput")}
                    </Text>
                    {capacityTable.columns.map((c) => (
                      <Text key={`${c.pool}-${c.ladderClass}`} style={{ flex: 1, color: theme.colors.textMuted, fontSize: 11 }}>
                        {t(c.labelKey)}
                      </Text>
                    ))}
                  </View>
                  {capacityTable.rows.map((row) => (
                    <View key={row.height} style={styles.capacityRow}>
                      <Text style={{ width: 56, color: theme.colors.text, fontSize: 12 }}>{row.height}p</Text>
                      {row.streams.map((count, i) => (
                        <Text
                          key={`${capacityTable.columns[i]?.pool}-${capacityTable.columns[i]?.ladderClass}`}
                          style={{ flex: 1, color: theme.colors.text, fontSize: 12 }}
                        >
                          {count === undefined ? "-" : t("admin.transcoding.videoSourceStreams", { count })}
                        </Text>
                      ))}
                    </View>
                  ))}
                  {(sysInfo.videoSessions.effectiveLimit ?? 0) > 0 ? (
                    <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
                      {t("admin.systemHealth.videoCapacityTotalNote", { limit: sysInfo.videoSessions.effectiveLimit })}
                    </Text>
                  ) : null}
                  {sysInfo.videoSessions.benchSource?.codec ? (
                    <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
                      {t("admin.transcoding.videoBenchSource", {
                        codec: sysInfo.videoSessions.benchSource.codec.toUpperCase(),
                        height: sysInfo.videoSessions.benchSource.height,
                      })}
                    </Text>
                  ) : null}
                </View>
              ) : sysInfo.videoSessions.evidence?.derived === false ? (
                <Text style={{ color: theme.colors.warning, fontSize: 11 }}>
                  {t("admin.systemHealth.videoCapacityNotMeasured")}
                </Text>
              ) : sysInfo.videoSessions.evidence ? (
                <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
                  {t("admin.systemHealth.videoCapacityEvidence", {
                    height: sysInfo.videoSessions.evidence.height ?? 0,
                    fps: (sysInfo.videoSessions.evidence.fps ?? 0).toFixed(1),
                    requiredFps: (sysInfo.videoSessions.evidence.requiredFps ?? 0).toFixed(1),
                    cpuBudget: sysInfo.videoSessions.evidence.cpuBudget ?? 0,
                  })}
                </Text>
              ) : null}
              <Text style={{ color: theme.colors.textMuted, fontSize: 11 }}>
                {t("admin.systemHealth.videoCapacityHint")}
              </Text>
            </View>
          </>
        )}

        {/* Server Info (collapsible) */}
        <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
          {t("admin.systemHealth.serverInfo")}
        </Text>
        <View style={[styles.card, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md, marginHorizontal: 16 }]}>
          <Pressable onPress={() => setServerInfoOpen((o) => !o)} style={styles.collapseHeader}>
            <Text style={{ color: theme.colors.text, fontSize: 14, fontWeight: "600", flex: 1 }}>
              {t("admin.systemHealth.serverInfo")}
            </Text>
            <Ionicons name={serverInfoOpen ? "chevron-up" : "chevron-down"} size={18} color={theme.colors.textMuted} />
          </Pressable>
          {serverInfoOpen && (
            <View>
              {serverInfoRows.map((row) =>
                row.value ? (
                  <View key={row.label} style={[styles.infoRow, { borderTopColor: theme.colors.border }]}>
                    <Text style={{ color: theme.colors.textMuted, fontSize: 13 }}>{row.label}</Text>
                    <Text style={{ color: theme.colors.text, fontSize: 13, flex: 1, textAlign: "right" }} numberOfLines={1}>{row.value}</Text>
                  </View>
                ) : null
              )}
              {sysInfo?.hwDevices && sysInfo.hwDevices.length > 0 && (
                <View style={[styles.infoRow, { borderTopColor: theme.colors.border, flexDirection: "column", alignItems: "flex-start", gap: 6 }]}>
                  <Text style={{ color: theme.colors.textMuted, fontSize: 11, textTransform: "uppercase" }}>
                    {t("admin.systemHealth.hwAcceleration")}
                  </Text>
                  <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
                    {sysInfo.hwDevices.map((d, i) => (
                      <View key={i} style={[styles.hwBadge, { backgroundColor: theme.colors.bg }]}>
                        <Text style={{ color: theme.colors.accent, fontSize: 11, fontWeight: "600" }}>
                          {[d.type?.replace("HW_ACCEL_TYPE_", ""), d.name].filter(Boolean).join(" - ")}
                        </Text>
                      </View>
                    ))}
                  </View>
                </View>
              )}
            </View>
          )}
        </View>
        {diagnosticOpen ? <DiagnosticExportModal onClose={() => setDiagnosticOpen(false)} /> : null}
      </ScrollView>
    </ScreenFrame>
  );
}

const styles = StyleSheet.create({
  sectionTitle: { fontSize: 13, fontWeight: "600", textTransform: "uppercase", marginTop: 20, marginBottom: 8, marginHorizontal: 16 },
  card: { padding: 16, overflow: "hidden" },
  diagnosticButton: { flexDirection: "row", alignItems: "center", justifyContent: "center", gap: 8, borderWidth: 1, minHeight: 48, marginTop: 16, marginHorizontal: 16 },
  metricRow: { flexDirection: "row", justifyContent: "space-between", alignItems: "center", gap: 8 },
  capacityRow: { flexDirection: "row", gap: 8 },
  progressTrack: { height: 8, borderRadius: 4, marginTop: 6 },
  progressFill: { height: 8, borderRadius: 4 },
  fineCard: { padding: 14, gap: 4 },
  fineHead: { flexDirection: "row", flexWrap: "wrap", justifyContent: "space-between", alignItems: "center", columnGap: 12, rowGap: 2 },
  fineTitle: { fontSize: 11, fontWeight: "600", textTransform: "uppercase", color: "#888" },
  fineLine: { fontSize: 12, color: "#888" },
  collapseHeader: { flexDirection: "row", alignItems: "center", justifyContent: "space-between" },
  infoRow: { flexDirection: "row", justifyContent: "space-between", paddingVertical: 10, borderTopWidth: StyleSheet.hairlineWidth },
  hwBadge: { paddingVertical: 4, paddingHorizontal: 8, borderRadius: 6 },
});
