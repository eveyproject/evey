import { View, Text, StyleSheet } from "react-native";
import { TVFlatList } from "../../../src/components/FocusScroll";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useTranslation } from "react-i18next";
import { playlistRefQuery, usePlayPlaylist } from "@evey/client";
import { toast } from "@evey/store";
import { mediaTypeLabelKey } from "../../../src/lib/mediaTypeLabel";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { usePlaylistDetail, type PlaylistItem } from "../../../src/api/playlists";
import { FocusableCard } from "../../../src/components/FocusableCard";
import { trackToQueueTrack, useMusicQueueStore } from "../../../src/stores/musicQueue";
import { ScreenState } from "../../../src/components/ScreenState";

export default function PlaylistDetailScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const theme = useTheme();
  const { t } = useTranslation();
  const router = useRouter();
  const setQueue = useMusicQueueStore((s) => s.setQueue);

  // A music track has no video page: /media/<track id> answers 404. It plays in
  // the music player with the playlist's other tracks, from the pressed one on,
  // using the metadata the playlist already carries.
  const playTrack = (items: PlaylistItem[], trackId: string) => {
    const tracks = items.filter((it) => it.media_type === "music");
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

  const { data: playlist, isLoading, isError, refetch } = usePlaylistDetail(id ?? "");
  // The player asks for the parental PIN itself.
  const { play: playVideos, pending: starting } = usePlayPlaylist({
    playlistId: id ?? "",
    items: playlist?.items ?? [],
    onPlay: ({ item }, ref) => router.push(`/player/${item.id}?${playlistRefQuery(ref)}` as never),
    onEmpty: () => toast.info(t("common.playAllEmpty")),
    onError: () => toast.error(t("common.error")),
  });

  // isError (the request failed) and !playlist (it answered with nothing) used
  // to share one branch, so a network failure read as "playlist not found" -
  // the exact wrong-permanence a retry is meant to fix.
  if (isLoading || isError) {
    return <ScreenState loading={isLoading} error={isError} onRetry={() => void refetch()} />;
  }

  if (!playlist) {
    return (
      <View style={[styles.center, { backgroundColor: theme.colors.bg }]}>
        <Text style={{ color: theme.colors.textMuted, fontSize: 20 }}>{t("media.playlists.notFound")}</Text>
      </View>
    );
  }

  const items = playlist.items ?? [];
  // Music and video have a player each: a mixed playlist plays the kind it opens with.
  const playAll = () => (items[0].media_type === "music" ? playTrack(items, items[0].media_item_id) : void playVideos());

  return (
    <View style={[styles.container, { backgroundColor: theme.colors.bg }]}>
      <Text style={[styles.header, { color: theme.colors.text }]}>{playlist.name}</Text>
      {playlist.description ? (
        <Text style={[styles.description, { color: theme.colors.textMuted }]}>{playlist.description}</Text>
      ) : null}
      {items.length > 0 ? (
        <View style={styles.actions}>
          <FocusableCard
            onPress={playAll}
            disabled={starting}
            hasTVPreferredFocus
            style={[styles.playAll, { backgroundColor: theme.colors.surface }]}
            accessibilityLabel={t("common.playAll")}
          >
            <Ionicons name="play" size={24} color={theme.colors.text} />
            <Text style={{ color: theme.colors.text, fontSize: 17, fontWeight: "600" }}>{t("common.playAll")}</Text>
          </FocusableCard>
        </View>
      ) : null}
      <TVFlatList
        data={items}
        keyExtractor={(item) => item.media_item_id}
        contentContainerStyle={{ paddingHorizontal: 24 }}
        ItemSeparatorComponent={() => <View style={{ height: 4 }} />}
        renderItem={({ item }) => (
          <PlaylistItemRow
            item={item}
            theme={theme}
            onPlayFrom={item.media_type === "music" ? undefined : () => void playVideos(item.media_item_id)}
            starting={starting}
            onPress={() =>
              item.media_type === "music" ? playTrack(items, item.media_item_id) : router.push(`/media/${item.media_item_id}`)
            }
          />
        )}
        ListEmptyComponent={
          <View style={styles.center}>
            <Text style={{ color: theme.colors.textMuted, fontSize: 20 }}>{t("common.noItems")}</Text>
          </View>
        }
        ListFooterComponent={
          items.length > 0 ? (
            <Text style={[styles.footer, { color: theme.colors.textMuted }]}>
              {t("common.item", { count: items.length })}
            </Text>
          ) : undefined
        }
      />
    </View>
  );
}

function PlaylistItemRow({
  item,
  theme,
  onPlayFrom,
  starting,
  onPress,
}: {
  item: PlaylistItem;
  theme: ReturnType<typeof useTheme>;
  /** Videos only: a track already plays from its row. */
  onPlayFrom?: () => void;
  starting: boolean;
  onPress: () => void;
}) {
  const { t } = useTranslation();
  // Translated, never the raw enum: a viewer read "movie" in every language.
  const typeKey = mediaTypeLabelKey(item.type);
  // A track names its artist where a video names its type.
  const typeLabel = item.media_type === "music" ? (item.artist ?? "") : typeKey ? t(typeKey) : "";

  return (
    <View style={styles.line}>
    <FocusableCard
      onPress={onPress}
      style={[styles.row, { borderBottomColor: theme.colors.border }]}
      accessibilityLabel={item.title ?? item.media_item_id}
    >
      <Text style={[styles.order, { color: theme.colors.accent }]}>
        {item.sort_order != null ? item.sort_order + 1 : "-"}
      </Text>
      <View style={{ flex: 1 }}>
        <Text style={[styles.itemTitle, { color: theme.colors.text }]} numberOfLines={1}>
          {item.title ?? item.media_item_id}
        </Text>
        <View style={{ flexDirection: "row", gap: 10, marginTop: 4 }}>
          {typeLabel ? (
            <Text style={{ color: theme.colors.textMuted, fontSize: 15 }}>{typeLabel}</Text>
          ) : null}
          {item.year ? (
            <Text style={{ color: theme.colors.textMuted, fontSize: 15 }}>{item.year}</Text>
          ) : null}
        </View>
      </View>
      <Text style={{ color: theme.colors.textMuted, fontSize: 21 }}>{"\u203A"}</Text>
    </FocusableCard>
    {onPlayFrom ? (
      <FocusableCard onPress={onPlayFrom} disabled={starting} style={styles.playFrom} accessibilityLabel={`${t("media.playlist.playFrom", "Play from here")}: ${item.title ?? item.media_item_id}`}>
        <Ionicons name="play" size={24} color={theme.colors.accent} />
      </FocusableCard>
    ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1 },
  center: { flex: 1, justifyContent: "center", alignItems: "center" },
  header: { fontSize: 30, fontWeight: "700", paddingHorizontal: 24, paddingTop: 32, paddingBottom: 8 },
  description: { fontSize: 17, paddingHorizontal: 24, paddingBottom: 16 },
  actions: { flexDirection: "row", paddingHorizontal: 24, paddingBottom: 12 },
  playAll: { flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 20, paddingVertical: 10, borderRadius: 8 },
  line: { flexDirection: "row", alignItems: "center", gap: 8 },
  playFrom: { width: 56, height: 48, alignItems: "center", justifyContent: "center", borderRadius: 8 },
  row: {
    flex: 1,
    flexDirection: "row",
    alignItems: "center",
    paddingHorizontal: 20,
    paddingVertical: 11,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  order: { width: 48, fontSize: 18, fontWeight: "600", fontVariant: ["tabular-nums"] },
  itemTitle: { fontSize: 18, fontWeight: "500" },
  footer: { fontSize: 15, textAlign: "center", paddingVertical: 16 },
});
