import { useState, useEffect, useRef } from "react";
import { View, Text, ScrollView, Pressable, ActivityIndicator, StyleSheet } from "react-native";
import { Stack } from "expo-router";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { eveyFetch } from "@evey/api";
import { toast } from "@evey/store";
import { useTheme } from "../../../src/providers/ThemeProvider";

const STATS_QUERY_KEY = ["admin", "artworks", "stats"];

interface ArtworkStats {
  totalRecords: number;
  withLocalPath: number;
  missingLocalPath: number;
  totalSizeBytes: number;
}

interface JobStatus {
  status: "running" | "done" | "failed";
  processed: number;
  total: number;
  errors: string[];
}

function useArtworkStats() {
  return useQuery<ArtworkStats>({
    queryKey: STATS_QUERY_KEY,
    queryFn: () =>
      eveyFetch<ArtworkStats>({ url: "/api/v1/admin/artworks/stats", method: "GET" }),
    staleTime: 30_000,
  });
}

function useStartDownload() {
  return useMutation<{ jobId: string; totalToDownload: number }, Error>({
    mutationFn: () =>
      eveyFetch<{ jobId: string; totalToDownload: number }>({
        url: "/api/v1/admin/artworks/download-all",
        method: "POST",
      }),
    // The screen toasts its own failure; without this the global net adds a second one.
    meta: { silentError: true },
  });
}

function useBackfillBlurhashes() {
  return useMutation<{ jobId: string; total: number }, Error>({
    mutationFn: () =>
      eveyFetch<{ jobId: string; total: number }>({
        url: "/api/v1/admin/artworks/backfill-blurhashes",
        method: "POST",
      }),
    // The screen toasts its own failure; without this the global net adds a second one.
    meta: { silentError: true },
  });
}

function usePurgeVariants() {
  return useMutation<{ removed: number }, Error>({
    mutationFn: () =>
      eveyFetch<{ removed: number }>({
        url: "/api/v1/admin/artworks/purge-variants",
        method: "POST",
      }),
    // The screen toasts its own failure; without this the global net adds a second one.
    meta: { silentError: true },
  });
}

function useJobStatus(jobId: string | null) {
  return useQuery<JobStatus>({
    queryKey: ["admin", "artworks", "job", jobId],
    queryFn: () =>
      eveyFetch<JobStatus>({
        url: `/api/v1/admin/artworks/download-all/${jobId}`,
        method: "GET",
      }),
    enabled: !!jobId,
    refetchInterval: (query) => {
      const s = query.state.data?.status;
      // "failed" was missing here: a failed job kept refetching every 2s
      // forever with no toast telling the admin it stopped progressing.
      if (s === "done" || s === "failed") return false;
      return 2000;
    },
    staleTime: 0,
  });
}

function formatPct(n: number, total: number): number {
  if (total === 0) return 0;
  return Math.round((n / total) * 100);
}

export default function ArtworksAdminScreen() {
  const theme = useTheme();
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [jobId, setJobId] = useState<string | null>(null);
  const prevDoneRef = useRef(false);

  const { data: stats, isLoading: statsLoading } = useArtworkStats();
  const startDownload = useStartDownload();
  const backfillBlurhashes = useBackfillBlurhashes();
  const purgeVariants = usePurgeVariants();
  const { data: job } = useJobStatus(jobId);

  useEffect(() => {
    if (!job || prevDoneRef.current) return;
    if (job.status === "done") {
      prevDoneRef.current = true;
      qc.invalidateQueries({ queryKey: STATS_QUERY_KEY });
      toast.success(t("admin.artworks.downloadComplete", "Artwork download complete"));
    } else if (job.status === "failed") {
      prevDoneRef.current = true;
      toast.error(t("admin.artworks.downloadJobFailed", "Artwork download failed"));
    }
  }, [job, qc, t]);

  function handleStartDownload() {
    prevDoneRef.current = false;
    startDownload.mutate(undefined, {
      onSuccess: (data) => setJobId(data.jobId),
      onError: () => toast.error(t("admin.artworks.downloadFailed", "Failed to start download")),
    });
  }

  function handleBackfillBlurhashes() {
    prevDoneRef.current = false;
    backfillBlurhashes.mutate(undefined, {
      onSuccess: (data) => setJobId(data.jobId),
      onError: () =>
        toast.error(t("admin.artworks.backfillBlurhashesFailed", "Failed to backfill blurhashes")),
    });
  }

  function handlePurgeVariants() {
    purgeVariants.mutate(undefined, {
      onSuccess: (data) =>
        toast.success(
          t("admin.artworks.purgeVariantsSuccess", {
            count: data.removed,
            defaultValue: `Removed ${data.removed} corrupt variant(s).`,
          }),
        ),
      onError: () =>
        toast.error(t("admin.artworks.purgeVariantsFailed", "Failed to purge variants")),
    });
  }

  const isRunning = !!jobId && job?.status === "running";
  const isDone = job?.status === "done";
  const s = makeStyles(theme);

  return (
    <ScrollView style={s.container} contentContainerStyle={s.content}>
      <Stack.Screen
        options={{
          headerShown: true,
          title: t("admin.artworks.title", "Artworks (local cache)"),
          headerStyle: { backgroundColor: theme.colors.surface },
          headerTintColor: theme.colors.text,
        }}
      />

      <Text style={s.subtitle}>
        {t("admin.artworks.subtitle", "Download TMDB artwork locally to serve WebP instead of redirecting")}
      </Text>

      {/* Stats card */}
      <View style={s.card}>
        <Text style={s.cardTitle}>{t("admin.artworks.cacheStatus", "Cache status")}</Text>

        {statsLoading ? (
          <ActivityIndicator color={theme.colors.accent} style={{ paddingVertical: theme.spacing.md }} />
        ) : stats ? (
          <View style={{ gap: theme.spacing.md }}>
            <View>
              <View style={s.rowBetween}>
                <Text style={s.muted}>
                  {stats.withLocalPath} / {stats.totalRecords} {t("admin.artworks.storedLocally", "artworks stored locally")}
                </Text>
                <Text style={s.muted}>{formatPct(stats.withLocalPath, stats.totalRecords)}%</Text>
              </View>
              <ProgressBar percent={formatPct(stats.withLocalPath, stats.totalRecords)} color={theme.colors.accent} bg={theme.colors.surfaceRaised} />
            </View>

            <View style={s.statsGrid}>
              <View style={s.statTile}>
                <Text style={s.statLabel}>{t("admin.artworks.totalRecords", "Total records")}</Text>
                <Text style={s.statValue}>{stats.totalRecords}</Text>
              </View>
              <View style={s.statTile}>
                <Text style={s.statLabel}>{t("admin.artworks.missing", "Missing local copy")}</Text>
                <Text style={[s.statValue, { color: theme.colors.warning }]}>{stats.missingLocalPath}</Text>
              </View>
            </View>
          </View>
        ) : (
          <Text style={s.muted}>{t("admin.artworks.statsUnavailable", "Stats unavailable")}</Text>
        )}
      </View>

      {/* Download section */}
      <View style={s.card}>
        <Text style={s.cardTitle}>{t("admin.artworks.downloadSection", "Download missing artworks")}</Text>
        <Text style={[s.muted, { marginBottom: theme.spacing.md }]}>
          {t(
            "admin.artworks.downloadDesc",
            "Downloads all artworks that have a TMDB source URL but no local copy. Artworks are stored in /data/artworks and served as WebP on demand.",
          )}
        </Text>

        <Pressable
          onPress={handleStartDownload}
          disabled={isRunning || startDownload.isPending}
          style={[s.btn, (isRunning || startDownload.isPending) && s.btnDisabled]}
          accessibilityRole="button"
          accessibilityLabel={t("admin.artworks.downloadMissing", "Download missing artworks")}
        >
          {isRunning ? (
            <ActivityIndicator color={theme.colors.onAccent} size="small" />
          ) : (
            <Ionicons
              name={isDone ? "checkmark-circle-outline" : "cloud-download-outline"}
              size={18}
              color={theme.colors.onAccent}
            />
          )}
          <Text style={s.btnText}>
            {isRunning
              ? t("admin.artworks.downloading", "Downloading...")
              : isDone
                ? t("admin.artworks.downloadAgain", "Download again")
                : t("admin.artworks.downloadMissing", "Download missing artworks")}
          </Text>
        </Pressable>

        {jobId && job ? (
          <View style={{ marginTop: theme.spacing.md }}>
            <View style={s.rowBetween}>
              <Text style={s.tiny}>
                {job.processed} / {job.total}
              </Text>
              <Text style={s.tiny}>
                {job.status === "done"
                  ? t("admin.artworks.done", "Done")
                  : `${formatPct(job.processed, job.total)}%`}
              </Text>
            </View>
            <ProgressBar
              percent={job.total > 0 ? formatPct(job.processed, job.total) : 0}
              color={job.status === "done" ? theme.colors.success : theme.colors.accent}
              bg={theme.colors.surfaceRaised}
            />
            {job.errors.length > 0 ? (
              <View style={{ marginTop: theme.spacing.sm }}>
                <Text style={[s.tiny, { color: theme.colors.warning }]}>
                  {job.errors.length} {t("admin.artworks.errorsPartial", "errors (partial download)")}
                </Text>
                {job.errors.slice(0, 20).map((e, i) => (
                  <Text key={i} style={s.errorLine} numberOfLines={1}>
                    {e}
                  </Text>
                ))}
              </View>
            ) : null}
          </View>
        ) : null}
      </View>

      {/* Blurhash backfill */}
      <View style={s.card}>
        <Text style={s.cardTitle}>
          {t("admin.artworks.backfillBlurhashesSection", "Backfill blurhash placeholders")}
        </Text>
        <Text style={[s.muted, { marginBottom: theme.spacing.md }]}>
          {t(
            "admin.artworks.backfillBlurhashesDesc",
            "Generate blurhash placeholders for artworks that pre-date the feature. Runs synchronously: roughly 1 minute per 2000 artworks. Existing placeholders are skipped.",
          )}
        </Text>
        <Pressable
          onPress={handleBackfillBlurhashes}
          disabled={backfillBlurhashes.isPending}
          style={[s.btn, backfillBlurhashes.isPending && s.btnDisabled]}
          accessibilityRole="button"
          accessibilityLabel={t("admin.artworks.backfillBlurhashesRun", "Backfill blurhashes")}
        >
          {backfillBlurhashes.isPending ? (
            <ActivityIndicator color={theme.colors.onAccent} size="small" />
          ) : (
            <Ionicons name="image-outline" size={18} color={theme.colors.onAccent} />
          )}
          <Text style={s.btnText}>
            {backfillBlurhashes.isPending
              ? t("admin.artworks.backfillBlurhashesRunning", "Backfilling...")
              : t("admin.artworks.backfillBlurhashesRun", "Backfill blurhashes")}
          </Text>
        </Pressable>
      </View>

      {/* Purge corrupt variants */}
      <View style={s.card}>
        <Text style={s.cardTitle}>
          {t("admin.artworks.purgeVariantsSection", "Purge corrupt poster variants")}
        </Text>
        <Text style={[s.muted, { marginBottom: theme.spacing.md }]}>
          {t(
            "admin.artworks.purgeVariantsDesc",
            "Delete 0-byte resized poster variants left behind by a failed or timed-out resize. They are regenerated automatically on demand, so this just clears them in bulk.",
          )}
        </Text>
        <Pressable
          onPress={handlePurgeVariants}
          disabled={purgeVariants.isPending}
          style={[s.btnSecondary, purgeVariants.isPending && s.btnDisabled]}
          accessibilityRole="button"
          accessibilityLabel={t("admin.artworks.purgeVariantsRun", "Purge corrupt variants")}
        >
          {purgeVariants.isPending ? (
            <ActivityIndicator color={theme.colors.text} size="small" />
          ) : (
            <Ionicons name="trash-outline" size={18} color={theme.colors.text} />
          )}
          <Text style={s.btnSecondaryText}>
            {purgeVariants.isPending
              ? t("admin.artworks.purgeVariantsRunning", "Purging...")
              : t("admin.artworks.purgeVariantsRun", "Purge corrupt variants")}
          </Text>
        </Pressable>
      </View>
    </ScrollView>
  );
}

function ProgressBar({ percent, color, bg }: { percent: number; color: string; bg: string }) {
  return (
    <View style={[barStyles.bg, { backgroundColor: bg }]}>
      <View style={[barStyles.fill, { backgroundColor: color, width: `${Math.min(100, Math.max(0, percent))}%` }]} />
    </View>
  );
}

const barStyles = StyleSheet.create({
  bg: { height: 6, borderRadius: 3, overflow: "hidden" },
  fill: { height: "100%", borderRadius: 3 },
});

function makeStyles(t: ReturnType<typeof useTheme>) {
  return StyleSheet.create({
    container: { flex: 1, backgroundColor: t.colors.bg },
    content: { padding: t.spacing.md, gap: t.spacing.md, paddingBottom: t.spacing.xl },
    subtitle: { color: t.colors.textMuted, fontSize: 13 },
    card: {
      backgroundColor: t.colors.surface,
      borderRadius: t.radii.md,
      padding: t.spacing.md,
      gap: t.spacing.sm,
    },
    cardTitle: { color: t.colors.text, fontSize: 16, fontWeight: "600" },
    muted: { color: t.colors.textMuted, fontSize: 13 },
    tiny: { color: t.colors.textMuted, fontSize: 11 },
    rowBetween: {
      flexDirection: "row",
      justifyContent: "space-between",
      alignItems: "center",
      marginBottom: 4,
    },
    statsGrid: { flexDirection: "row", gap: t.spacing.sm },
    statTile: {
      flex: 1,
      backgroundColor: t.colors.surfaceRaised,
      borderRadius: t.radii.sm,
      padding: t.spacing.sm + 2,
      gap: 2,
    },
    statLabel: { color: t.colors.textMuted, fontSize: 11 },
    statValue: { color: t.colors.text, fontSize: 16, fontWeight: "700" },
    btn: {
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "center",
      gap: t.spacing.sm,
      backgroundColor: t.colors.accent,
      paddingVertical: t.spacing.sm + 2,
      paddingHorizontal: t.spacing.md,
      borderRadius: t.radii.md,
    },
    btnDisabled: { opacity: 0.5 },
    btnText: { color: t.colors.onAccent, fontSize: 14, fontWeight: "600" },
    btnSecondary: {
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "center",
      gap: t.spacing.sm,
      backgroundColor: t.colors.surfaceRaised,
      paddingVertical: t.spacing.sm + 2,
      paddingHorizontal: t.spacing.md,
      borderRadius: t.radii.md,
    },
    btnSecondaryText: { color: t.colors.text, fontSize: 14, fontWeight: "600" },
    errorLine: { color: t.colors.textMuted, fontFamily: "monospace", fontSize: 10 },
  });
}
