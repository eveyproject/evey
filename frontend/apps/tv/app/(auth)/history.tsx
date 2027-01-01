import { useCallback, useEffect, useRef, useState } from "react";
import { View, Text, StyleSheet } from "react-native";
import { TVFlatList } from "../../src/components/FocusScroll";
import { router } from "expo-router";
import { useTranslation } from "react-i18next";
import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import {
  playbackServiceGetWatchHistory,
  usePlaybackServiceMarkAsUnwatched,
  getPlaybackServiceGetWatchHistoryQueryKey,
  watchHistoryLabel,
} from "@evey/api";
import type { V1WatchProgress } from "@evey/api";
import { formatDurationMs, isPositive } from "@evey/api";
import { toast, useDemoStore } from "@evey/store";
import { invalidateWatchedState } from "@evey/client";
import { useTheme } from "../../src/providers/ThemeProvider";
import { progressPercent } from "../../src/lib/progressPercent";
import { ScreenState } from "../../src/components/ScreenState";
import { FocusableCard } from "../../src/components/FocusableCard";
import { DEEP_SCREEN_GUTTER } from "../../src/lib/tvLayout";

function formatDate(iso: string | undefined): string {
  if (!iso) return "";
  return new Date(iso).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function tvHistoryKeyExtractor(item: V1WatchProgress) {
  return item.id ?? item.mediaItemId ?? "";
}

function TVHistorySeparator() {
  return <View style={{ height: 4 }} />;
}

const HISTORY_PAGE_SIZE = 30;

export default function HistoryScreen() {
  const theme = useTheme();
  const { t } = useTranslation();
  const qc = useQueryClient();

  // Pages of HISTORY_PAGE_SIZE by keyset cursor, loaded as the list is
  // scrolled: the screen used to ask for 50 and stop there, with nothing
  // saying older entries existed (mobile already pages). The key keeps the
  // generated prefix so the unwatch invalidation still refreshes it.
  const { data, isLoading, isError, refetch, fetchNextPage, hasNextPage, isFetchingNextPage } = useInfiniteQuery({
    queryKey: [...getPlaybackServiceGetWatchHistoryQueryKey(), "pages"],
    initialPageParam: "" as string,
    queryFn: ({ pageParam, signal }) =>
      playbackServiceGetWatchHistory(
        { "pagination.pageSize": HISTORY_PAGE_SIZE, ...(pageParam ? { "pagination.cursor": pageParam } : {}) },
        signal,
      ),
    getNextPageParam: (last) => last.pagination?.nextCursor || undefined,
    // What was just watched is the reason to open this screen: a list kept
    // from the last visit showed it empty, or without the title.
    refetchOnMount: "always",
  });
  const items = data?.pages.flatMap((p) => p.items ?? []) ?? [];
  const handleEndReached = useCallback(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, fetchNextPage]);

  // Demo: the server refuses removing from the shared history.
  const demo = useDemoStore((st) => st.demoMode);
  const unwatch = usePlaybackServiceMarkAsUnwatched({
    mutation: {
      onSuccess: () => {
        invalidateWatchedState(qc);
      },
      onError: () => toast.error(t("auth.watchHistory.clearFailed", "Could not remove from history")),
    },
  });

  // A removed row takes the focus away with it, and the remote then landed
  // on the first title: one more press opened it instead of removing the next
  // entry. The removal button of the row that takes the place inherits it.
  const leaving = useRef<{ gone: string; heir: string | null } | null>(null);
  const [heir, setHeir] = useState<{ id: string | null; n: number }>({ id: null, n: 0 });
  // A list that fills in under the empty state has its first row ask too.
  const count = useRef(items.length);
  const [firstRow, setFirstRow] = useState(0);
  const ids = items.map((i) => i.mediaItemId ?? "").join("|");
  useEffect(() => {
    const present = ids ? ids.split("|") : [];
    if (count.current === 0 && present.length > 0 && data) setFirstRow((n) => n + 1);
    if (data) count.current = present.length;
    const left = leaving.current;
    if (!left || present.includes(left.gone)) return;
    leaving.current = null;
    if (left.heir && present.includes(left.heir)) setHeir((h) => ({ id: left.heir, n: h.n + 1 }));
  }, [ids, data]);

  // Only the row that opened the screen asks for the focus: the one that
  // becomes first after a removal would take it back from the button.
  const opener = useRef<string | null>(null);
  if (opener.current === null && items.length > 0) opener.current = items[0]?.mediaItemId ?? "";

  const renderHistoryItem = useCallback(
    ({ item, index }: { item: V1WatchProgress; index: number }) => (
      <HistoryItem
        item={item}
        theme={theme}
        isFirst={(item.mediaItemId ?? "") === opener.current}
        focusRequest={index === 0 ? firstRow : 0}
        removeFocusRequest={heir.id !== null && heir.id === item.mediaItemId ? heir.n : 0}
        onPress={() => item.mediaItemId && router.push(`/media/${item.mediaItemId}`)}
        onRemove={
          demo
            ? undefined
            : () => {
                if (!item.mediaItemId) return;
                const next = items[index + 1] ?? items[index - 1];
                leaving.current = { gone: item.mediaItemId, heir: next?.mediaItemId ?? null };
                unwatch.mutate({ mediaItemId: item.mediaItemId });
              }
        }
        isPending={unwatch.isPending}
      />
    ),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [theme, unwatch, demo, heir, firstRow, ids],
  );

  // "Empty" and "the server did not answer" are different sentences, and this
  // screen used to say the first for both.
  if (isLoading || isError) {
    return <ScreenState loading={isLoading} error={isError} onRetry={() => void refetch()} />;
  }

  return (
    <View style={[styles.container, { backgroundColor: theme.colors.bg }]}>
      <Text style={[styles.header, { color: theme.colors.text }]}>{t("common.watchHistory.title")}</Text>

      {items.length === 0 ? (
        <View style={styles.center}>
          <Text style={{ color: theme.colors.textMuted, fontSize: 20, marginBottom: 16 }}>{t("auth.watchHistory.noHistory")}</Text>
          {/* Focusable target for the empty state - without it the remote has
              nowhere to go and gets stuck on this screen (no other control
              is rendered when the list is empty). */}
          <FocusableCard
            onPress={() => router.push("/(auth)/(tabs)/library")}
            hasTVPreferredFocus
            style={[styles.emptyAction, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}
            accessibilityLabel={t("media.library.libraries")}
          >
            <Text style={{ color: theme.colors.accent, fontSize: 17, fontWeight: "600" }}>{t("media.library.libraries")}</Text>
          </FocusableCard>
        </View>
      ) : (
        <TVFlatList
          data={items}
          keyExtractor={tvHistoryKeyExtractor}
          contentContainerStyle={{ paddingHorizontal: DEEP_SCREEN_GUTTER, paddingTop: 10, paddingBottom: 64 }}
          ItemSeparatorComponent={TVHistorySeparator}
          renderItem={renderHistoryItem}
          initialNumToRender={8}
          maxToRenderPerBatch={10}
          windowSize={5}
          removeClippedSubviews={true}
          onEndReached={handleEndReached}
          onEndReachedThreshold={0.5}
        />
      )}
    </View>
  );
}

function HistoryItem({
  item,
  theme,
  isFirst,
  focusRequest,
  removeFocusRequest,
  onPress,
  onRemove,
  isPending,
}: {
  item: V1WatchProgress;
  theme: ReturnType<typeof useTheme>;
  isFirst?: boolean;
  focusRequest?: number;
  removeFocusRequest?: number;
  onPress: () => void;
  // Absent on the demo: the history is the shared account's there.
  onRemove?: () => void;
  isPending: boolean;
}) {
  const { t } = useTranslation();
  const pct = progressPercent(item.percentComplete);
  const label = watchHistoryLabel(item) ?? t("auth.watchHistory.unknownMedia", "Unknown media");

  return (
    <View style={styles.rowWrap}>
    <FocusableCard
      onPress={onPress}
      hasTVPreferredFocus={isFirst}
      focusRequest={focusRequest}
      style={[styles.row, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}
      accessibilityLabel={label}
    >
      <View style={{ flex: 1, gap: 4 }}>
        <Text style={{ color: theme.colors.text, fontSize: 18, fontWeight: "500" }} numberOfLines={1}>
          {label}
          {item.playCount && item.playCount > 1 ? ` (x${item.playCount})` : ""}
        </Text>
        <Text style={{ color: theme.colors.textMuted, fontSize: 15 }}>
          {formatDate(item.lastPlayedAt)}
        </Text>
        {isPositive(item.durationMs) && (
          <Text style={{ color: theme.colors.textMuted, fontSize: 15 }}>
            {/* formatDurationMs answers "" at zero, which printed a title as
                "  / 1h 27min" - a hole where the position should be. */}
            {formatDurationMs(item.positionMs) || "0min"} / {formatDurationMs(item.durationMs)}
          </Text>
        )}
        <View style={{ flexDirection: "row", alignItems: "center", gap: 8, marginTop: 4 }}>
          <View style={[styles.progressBar, { backgroundColor: theme.colors.border }]}>
            <View style={[styles.progressFill, { width: `${pct}%`, backgroundColor: theme.colors.accent }]} />
          </View>
          <Text style={{ color: theme.colors.textMuted, fontSize: 13 }}>{Math.round(pct)}%</Text>
        </View>
      </View>
    </FocusableCard>
    {/* A remote has no swipe and no long-press, so the removal action has to be
        its own focusable sibling rather than a gesture on the row. Without it
        the mutation below was wired but unreachable. */}
    {onRemove ? (
    <FocusableCard
      onPress={onRemove}
      disabled={isPending}
      focusRequest={removeFocusRequest}
      accessibilityLabel={t("auth.watchHistory.removeFromHistory", "Remove from history")}
      style={[styles.removeAction, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}
    >
      <Text style={{ color: isPending ? theme.colors.textMuted : theme.colors.danger, fontSize: 17, fontWeight: "600" }}>
        {t("common.remove", "Remove")}
      </Text>
    </FocusableCard>
    ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1 },
  center: { flex: 1, justifyContent: "center", alignItems: "center" },
  header: { fontSize: 30, fontWeight: "700", paddingHorizontal: DEEP_SCREEN_GUTTER, paddingTop: 32, paddingBottom: 6 },
  rowWrap: { flexDirection: "row", alignItems: "stretch", gap: 10 },
  row: { flex: 1, flexDirection: "row", alignItems: "center", padding: 20 },
  removeAction: { justifyContent: "center", paddingHorizontal: 24 },
  progressBar: { width: 120, height: 6, borderRadius: 3, overflow: "hidden" },
  progressFill: { height: "100%", borderRadius: 3 },
  emptyAction: { paddingHorizontal: 24, paddingVertical: 10 },
});
