import { useState, useCallback } from "react";
import {
  View,
  Text,
  FlatList,
  TouchableOpacity,
  Pressable,
  ActivityIndicator,
  StyleSheet,
} from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import Ionicons from "@expo/vector-icons/Ionicons";
import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { useTranslation } from "react-i18next";
import { mediaTypeLabelKey, playlistRefQuery, usePlayPlaylist } from "@evey/client";
import { toast } from "@evey/store";
import { usePlaylistDownloadAll } from "../../../src/hooks/usePlaylistDownloadAll";
import { ParentalPINModal } from "../../../src/components/ParentalPINModal";
import { useParentalGate } from "../../../src/hooks/useParentalGate";
import { AppAlert } from "../../../src/components/AppAlert";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { useDemoLock, DEMO_LOCKED_OPACITY, type DemoLockProps } from "../../../src/hooks/useDemoLock";
import { LoadFailed } from "../../../src/components/LoadFailed";
import { usePlaylistDetail, useDeletePlaylist, useRemoveFromPlaylist, useReorderPlaylistItems, useUpdatePlaylist, type PlaylistItem } from "../../../src/api/playlists";
import { SmartRulesEditor, type SmartRule } from "../../../src/components/SmartRulesEditor";
import { trackToQueueTrack, useMusicQueueStore } from "../../../src/stores/musicQueue";

function PlaylistItemRow({
  item,
  index,
  total,
  isManual,
  theme,
  t,
  onPress,
  onPlayFrom,
  starting,
  onMoveUp,
  onMoveDown,
  onRemove,
  lock,
}: {
  item: PlaylistItem;
  index: number;
  total: number;
  isManual: boolean;
  theme: ReturnType<typeof useTheme>;
  t: ReturnType<typeof useTranslation>["t"];
  onPress: () => void;
  /** Videos only: a track already plays from its row. */
  onPlayFrom?: () => void;
  starting: boolean;
  onMoveUp: () => void;
  onMoveDown: () => void;
  onRemove: () => void;
  lock: DemoLockProps;
}) {
  // A track names its artist where a video names its type.
  const typeKey = mediaTypeLabelKey(item.type);
  const typeLabel = item.media_type === "music" ? item.artist : typeKey ? t(typeKey) : null;

  return (
    <TouchableOpacity
      style={[styles.row, { borderBottomColor: theme.colors.border }]}
      activeOpacity={0.7}
      onPress={onPress}
      // One accessible row would hide its own buttons from VoiceOver: the title
      // is the button a screen reader opens, beside the others.
      accessible={false}
    >
      {isManual && (
        <View style={{ alignItems: "center", marginRight: 8 }}>
          <Pressable onPress={onMoveUp} disabled={index === 0} style={[styles.moveBtn, lock.disabled ? { opacity: DEMO_LOCKED_OPACITY } : null]} accessible={true} accessibilityLabel={t("media.playlist.moveItemUp")} accessibilityRole="button" {...lock}>
            <Ionicons name="chevron-up" size={20} color={index === 0 ? theme.colors.border : theme.colors.textMuted} />
          </Pressable>
          <Text style={[styles.order, { color: theme.colors.accent }]}>
            {item.sort_order != null ? item.sort_order + 1 : index + 1}
          </Text>
          <Pressable onPress={onMoveDown} disabled={index === total - 1} style={[styles.moveBtn, lock.disabled ? { opacity: DEMO_LOCKED_OPACITY } : null]} accessible={true} accessibilityLabel={t("media.playlist.moveItemDown")} accessibilityRole="button" {...lock}>
            <Ionicons name="chevron-down" size={20} color={index === total - 1 ? theme.colors.border : theme.colors.textMuted} />
          </Pressable>
        </View>
      )}
      {!isManual && (
        <Text style={[styles.order, { color: theme.colors.accent }]}>
          {item.sort_order != null ? item.sort_order + 1 : "-"}
        </Text>
      )}
      <TouchableOpacity
        style={{ flex: 1 }}
        activeOpacity={0.7}
        onPress={onPress}
        accessible={true}
        accessibilityLabel={item.title ?? item.media_item_id}
        accessibilityRole="button"
      >
        <Text style={[styles.itemTitle, { color: theme.colors.text }]} numberOfLines={1}>
          {item.title ?? item.media_item_id}
        </Text>
        <View style={{ flexDirection: "row", gap: 8, marginTop: 2 }}>
          {typeLabel ? (
            <Text style={[styles.badge, { color: theme.colors.textMuted }]}>{typeLabel}</Text>
          ) : null}
          {item.year ? (
            <Text style={[styles.badge, { color: theme.colors.textMuted }]}>{item.year}</Text>
          ) : null}
        </View>
      </TouchableOpacity>
      {onPlayFrom && (
        <Pressable onPress={onPlayFrom} disabled={starting} style={styles.playBtn} accessible={true} accessibilityLabel={`${t("media.playlist.playFrom")}: ${item.title ?? item.media_item_id}`} accessibilityRole="button">
          <Ionicons name="play" size={20} color={theme.colors.accent} />
        </Pressable>
      )}
      {isManual && (
        <Pressable onPress={onRemove} hitSlop={8} style={{ padding: 4, opacity: lock.disabled ? DEMO_LOCKED_OPACITY : 1 }} accessible={true} accessibilityLabel={t("media.playlist.removeItem")} accessibilityRole="button" {...lock}>
          <Ionicons name="close-circle-outline" size={18} color={theme.colors.textMuted} />
        </Pressable>
      )}
      <Ionicons name="chevron-forward" size={16} color={theme.colors.textMuted} accessible={false} accessibilityElementsHidden importantForAccessibility="no" />
    </TouchableOpacity>
  );
}

export default function PlaylistDetailScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const theme = useTheme();
  const { t } = useTranslation();
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const setQueue = useMusicQueueStore((s) => s.setQueue);
  // A music track has no video page: /media/<track id> answers 404. It plays in
  // the music player with the playlist's other tracks, from the pressed one on,
  // using the metadata the playlist already carries.
  const playTrack = (all: PlaylistItem[], trackId: string) => {
    const tracks = all.filter((it) => it.media_type === "music");
    const queue = tracks.map((it) =>
      trackToQueueTrack({
        id: it.media_item_id,
        title: it.title,
        artist: it.artist,
        album: it.album,
        duration: it.duration,
        coverArtUrl: it.cover_art_url,
      }),
    );
    setQueue(queue, Math.max(0, tracks.findIndex((it) => it.media_item_id === trackId)));
  };
  const deleteMutation = useDeletePlaylist();
  const removeMutation = useRemoveFromPlaylist();
  const reorderMutation = useReorderPlaylistItems();
  // The demo's playlists are the shared account's: every edit here is greyed.
  const { lock } = useDemoLock();

  const { data: playlist, isLoading, isError, refetch } = usePlaylistDetail(id ?? "");
  const updatePlaylist = useUpdatePlaylist();
  const isManual = playlist?.type === "manual";
  const isSmart = playlist?.type?.includes("smart") ?? false;
  const [showRulesEditor, setShowRulesEditor] = useState(false);

  const confirmDelete = () => {
    AppAlert.alert(
      t("common.delete"),
      t("media.playlist.confirmDelete", { name: playlist?.name }),
      [
        { text: t("common.cancel"), style: "cancel" },
        {
          text: t("common.delete"),
          style: "destructive",
          onPress: async () => {
            try {
              await deleteMutation.mutateAsync(id ?? "");
              toast.success(t("media.playlist.playlistDeleted"));
              router.back();
            } catch {
              AppAlert.alert(t("common.error"), t("media.playlist.deleteError"));
            }
          },
        },
      ],
    );
  };

  const handleMove = useCallback(async (fromIdx: number, dir: -1 | 1) => {
    if (!playlist?.items || !id) return;
    const items = [...playlist.items];
    const toIdx = fromIdx + dir;
    if (toIdx < 0 || toIdx >= items.length) return;
    [items[fromIdx], items[toIdx]] = [items[toIdx], items[fromIdx]];
    const reordered = items.map((it, i) => ({ mediaItemId: it.media_item_id, sortOrder: i }));
    // mutate, not mutateAsync: an awaited rejection nobody catches is an
    // unhandled promise; the failure is reported here.
    reorderMutation.mutate({ playlistId: id, items: reordered }, {
      onError: () => toast.error(t("media.playlist.reorderFailed")),
    });
  }, [playlist, id, reorderMutation, t]);

  const handleRemove = useCallback((mediaItemId: string) => {
    if (!id) return;
    AppAlert.alert(t("common.remove") || "Remove", t("media.playlist.confirmRemoveItem") || "Remove from playlist?", [
      { text: t("common.cancel"), style: "cancel" },
      { text: t("common.remove") || "Remove", style: "destructive", onPress: () => removeMutation.mutate({ playlistId: id, mediaItemId }, {
        onSuccess: () => toast.success(t("media.playlist.removedFromPlaylist")),
        onError: () => toast.error(t("media.playlist.failedRemove")),
      }) },
    ]);
  }, [id, removeMutation, t]);

  const { downloadAll, downloading: downloadingAll } = usePlaylistDownloadAll(
    (playlist?.items ?? []).map((it) => it.media_item_id).filter(Boolean),
  );

  const { needsPinFor, profileId: gateProfileId } = useParentalGate(undefined);
  const [pinTarget, setPinTarget] = useState<string | null>(null);
  const { play: playVideos, pending: starting } = usePlayPlaylist({
    playlistId: id ?? "",
    items: playlist?.items ?? [],
    onPlay: ({ item }, ref) => {
      const target = `/(auth)/player/${item.id}?${playlistRefQuery(ref)}`;
      // The player is reached without the title's page, where the PIN is asked.
      if (needsPinFor(item.officialRating)) setPinTarget(target);
      else router.push(target as never);
    },
    onEmpty: () => toast.info(t("common.playAllEmpty")),
    onError: () => toast.error(t("common.error")),
  });

  const headerRight = () => (
    <View style={{ flexDirection: "row", alignItems: "center", gap: 16, marginRight: 8 }}>
      {(playlist?.items?.length ?? 0) > 0 && (
        <TouchableOpacity
          onPress={() => { void downloadAll(); }}
          disabled={downloadingAll}
          hitSlop={8}
          accessible={true}
          accessibilityLabel={t("media.playlist.download")}
          accessibilityRole="button"
          testID="playlist-download-all"
        >
          {downloadingAll ? <ActivityIndicator size="small" color={theme.colors.accent} /> : <Ionicons name="download-outline" size={22} color={theme.colors.text} />}
        </TouchableOpacity>
      )}
      <TouchableOpacity onPress={confirmDelete} hitSlop={8} style={lock.disabled ? { opacity: DEMO_LOCKED_OPACITY } : undefined} accessible={true} accessibilityLabel={t("common.delete")} accessibilityRole="button" {...lock}>
        <Ionicons name="trash-outline" size={22} color={theme.colors.error} />
      </TouchableOpacity>
    </View>
  );

  if (isLoading) {
    return (
      <View style={[styles.center, { backgroundColor: theme.colors.bg }]}>
        <Stack.Screen
          options={{
            headerShown: true,
            title: t("common.playlists"),
            headerStyle: { backgroundColor: theme.colors.surface },
            headerTintColor: theme.colors.text,
          }}
        />
        <ActivityIndicator color={theme.colors.accent} size="large" />
      </View>
    );
  }

  // A failed fetch is NOT "this playlist does not exist". Both used to render
  // the same sentence, so a server that did not answer told the user their
  // playlist was gone - and offered nothing to do about it. Same defect, same
  // day, on the web twin.
  const playlistHeader = (
    <Stack.Screen
      options={{
        headerShown: true,
        title: t("common.playlists"),
        headerStyle: { backgroundColor: theme.colors.surface },
        headerTintColor: theme.colors.text,
      }}
    />
  );

  if (isError) {
    return (
      <View style={[styles.center, { backgroundColor: theme.colors.bg }]}>
        {playlistHeader}
        <LoadFailed onRetry={() => void refetch()} />
      </View>
    );
  }

  if (!playlist) {
    return (
      <View style={[styles.center, { backgroundColor: theme.colors.bg }]}>
        {playlistHeader}
        <Text style={{ color: theme.colors.textMuted }}>{t("media.playlist.notFound")}</Text>
      </View>
    );
  }

  const items = playlist.items ?? [];
  // Music and video have a player each: a mixed playlist plays the kind it opens with.
  const playAll = () => (items[0].media_type === "music" ? playTrack(items, items[0].media_item_id) : void playVideos());

  return (
    <View style={[styles.container, { backgroundColor: theme.colors.bg, paddingLeft: insets.left, paddingRight: insets.right }]}>
      <Stack.Screen
        options={{
          headerShown: true,
          title: playlist.name,
          headerStyle: { backgroundColor: theme.colors.surface },
          headerTintColor: theme.colors.text,
          headerRight,
        }}
      />
      {/* Manual/smart type badge under the header (web parity). */}
      <View style={{ alignSelf: "flex-start", marginHorizontal: 16, marginTop: 8, backgroundColor: isSmart ? theme.colors.accent : theme.colors.surfaceRaised, borderRadius: 4, paddingHorizontal: 6, paddingVertical: 2 }}>
        <Text style={{ color: isSmart ? theme.colors.onAccent : theme.colors.textMuted, fontSize: 10, fontWeight: "700" }}>
          {isSmart ? t("media.playlist.smart") : t("media.playlist.manual")}
        </Text>
      </View>
      {playlist.description ? (
        <Text style={[styles.description, { color: theme.colors.textMuted }]}>
          {playlist.description}
        </Text>
      ) : null}
      {isSmart && (
        <Pressable
          onPress={() => setShowRulesEditor(true)}
          style={{ flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: 16, paddingVertical: 8, opacity: lock.disabled ? DEMO_LOCKED_OPACITY : 1 }}
          accessible={true}
          accessibilityLabel={t("media.playlist.editRules") || "Edit Rules"}
          accessibilityRole="button"
          {...lock}
        >
          <Ionicons name="options-outline" size={16} color={theme.colors.accent} />
          <Text style={{ color: theme.colors.accent, fontSize: 13, fontWeight: "600" }}>
            {t("media.playlist.editRules") || "Edit Rules"} ({playlist.rules?.length ?? 0})
          </Text>
        </Pressable>
      )}
      {items.length > 0 && (
        <TouchableOpacity
          onPress={playAll}
          disabled={starting}
          style={[styles.playAll, { backgroundColor: theme.colors.accent }]}
          accessible={true}
          accessibilityLabel={t("common.playAll")}
          accessibilityRole="button"
        >
          {starting ? <ActivityIndicator size="small" color={theme.colors.onAccent} /> : <Ionicons name="play" size={18} color={theme.colors.onAccent} />}
          <Text style={{ color: theme.colors.onAccent, fontSize: 15, fontWeight: "600" }}>{t("common.playAll")}</Text>
        </TouchableOpacity>
      )}
      <FlatList
        contentContainerStyle={{ paddingBottom: insets.bottom }}
        data={items}
        keyExtractor={(item) => item.media_item_id}
        renderItem={({ item, index }) => (
          <PlaylistItemRow
            item={item}
            index={index}
            total={items.length}
            isManual={isManual}
            theme={theme}
            t={t}
            onPress={() =>
              item.media_type === "music" ? playTrack(items, item.media_item_id) : router.push(`/media/${item.media_item_id}`)
            }
            onPlayFrom={item.media_type === "music" ? undefined : () => void playVideos(item.media_item_id)}
            starting={starting}
            onMoveUp={() => handleMove(index, -1)}
            onMoveDown={() => handleMove(index, 1)}
            onRemove={() => handleRemove(item.media_item_id)}
            lock={lock}
          />
        )}
        ListEmptyComponent={
          <View style={styles.center}>
            <Text style={{ color: theme.colors.textMuted }}>{t("common.noItems")}</Text>
          </View>
        }
        ListFooterComponent={
          items.length > 0 ? (
            <Text style={[styles.footer, { color: theme.colors.textMuted }]}>
              {t("common.itemCount", "{{count}} items", { count: items.length })}
            </Text>
          ) : undefined
        }
      />
      {gateProfileId ? (
        <ParentalPINModal
          visible={!!pinTarget}
          onClose={() => setPinTarget(null)}
          onVerified={() => {
            const target = pinTarget;
            setPinTarget(null);
            if (target) router.push(target as never);
          }}
          profileId={gateProfileId}
        />
      ) : null}
      {isSmart && (
        <SmartRulesEditor
          visible={showRulesEditor}
          onClose={() => setShowRulesEditor(false)}
          rules={(playlist.rules ?? []).map((r) => ({ field: r.field as SmartRule["field"], operator: (r.operator || "eq") as SmartRule["operator"], value: r.value }))}
          onSave={(newRules) => {
            if (!id) return;
            // The sheet closes right after this call regardless (SmartRulesEditor
            // does not await onSave), so the outcome has to speak for itself.
            updatePlaylist.mutate({ id, rules: newRules }, {
              onSuccess: () => toast.success(t("media.playlist.updated")),
              onError: () => toast.error(t("media.playlist.updateFailed")),
            });
          }}
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1 },
  center: { flex: 1, justifyContent: "center", alignItems: "center" },
  description: { fontSize: 13, paddingHorizontal: 16, paddingTop: 12, paddingBottom: 8 },
  row: { flexDirection: "row", alignItems: "center", paddingHorizontal: 16, paddingVertical: 8, borderBottomWidth: StyleSheet.hairlineWidth },
  playAll: { flexDirection: "row", alignItems: "center", justifyContent: "center", gap: 8, minHeight: 44, borderRadius: 8, marginHorizontal: 16, marginVertical: 8 },
  playBtn: { width: 44, height: 44, alignItems: "center", justifyContent: "center" },
  moveBtn: { width: 44, height: 36, alignItems: "center", justifyContent: "center" },
  order: { minWidth: 32, textAlign: "center", fontSize: 14, fontWeight: "600", fontVariant: ["tabular-nums"] },
  itemTitle: { fontSize: 15, fontWeight: "500" },
  badge: { fontSize: 11 },
  footer: { fontSize: 12, textAlign: "center", paddingVertical: 16 },
});
