import { useState } from "react";
import { View, Text, StyleSheet } from "react-native";
import { TVFlatList, RevealPressable } from "../../../../src/components/FocusScroll";
import Ionicons from "@expo/vector-icons/Ionicons";
import { Image } from "expo-image";
import { useLocalSearchParams, Stack } from "expo-router";
import { useTranslation } from "react-i18next";
import { useMusicServiceListTracks, formatTime } from "@evey/api";
import type { V1Track } from "@evey/api";
import { useTheme } from "../../../../src/providers/ThemeProvider";
import { useServerUrl } from "../../../../src/hooks/useServerUrl";
import { useAuthHeaders } from "../../../../src/hooks/useAuthenticatedImage";
import { FocusableCard } from "../../../../src/components/FocusableCard";
import { ScreenState } from "../../../../src/components/ScreenState";
import { useMusicQueueStore, type QueueTrack } from "../../../../src/stores/musicQueue";
import { coverArtUri } from "../../../../src/lib/artwork";
import { useQueueActions } from "../../../../src/lib/useQueueActions";

const ALBUM_ART_SIZE = 160;

function trackToQueueTrack(t: V1Track): QueueTrack {
  return {
    id: t.id ?? "",
    title: t.title ?? "",
    artist: t.artist ?? "",
    album: t.album ?? "",
    duration: t.duration ?? 0,
  };
}

// The "+" beside a track: one press to the right of the row, so OK on the
// row still plays. A track already queued shows a tick.
function QueueButton({ queued, label, onPress }: { queued: boolean; label: string; onPress: () => void }) {
  const theme = useTheme();
  const [focused, setFocused] = useState(false);
  return (
    <RevealPressable
      onPress={onPress}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ selected: queued }}
      style={[
        styles.queueButton,
        {
          backgroundColor: focused ? theme.colors.accent : "transparent",
          borderColor: focused || queued ? theme.colors.accent : theme.colors.border,
        },
      ]}
    >
      <Ionicons name={queued ? "checkmark" : "add"} size={22} color={focused ? theme.colors.onAccent : queued ? theme.colors.accent : theme.colors.text} />
    </RevealPressable>
  );
}

function trackKeyExtractor(item: V1Track) {
  return item.id ?? "";
}

export default function AlbumDetailScreen() {
  const { id, libraryId } = useLocalSearchParams<{ id: string; libraryId?: string }>();
  const theme = useTheme();
  const { t } = useTranslation();
  const serverUrl = useServerUrl();
  const authHeaders = useAuthHeaders();

  const albumId = id ?? "";
  const libId = libraryId ?? "";

  const currentIndex = useMusicQueueStore((s) => s.currentIndex);
  const queue = useMusicQueueStore((s) => s.queue);
  const setQueue = useMusicQueueStore((s) => s.setQueue);
  const queueTracks = useQueueActions();
  const queuedIds = new Set(queue.map((q) => q.id));
  const currentTrackId = currentIndex >= 0 && currentIndex < queue.length ? queue[currentIndex].id : undefined;

  const { data: tracks, isLoading, isError, refetch } = useMusicServiceListTracks(
    { libraryId: libId, albumId },
    { query: { enabled: !!libId && !!albumId, select: (d) => d.tracks ?? [] } },
  );

  const items = tracks ?? [];
  const albumTitle = items[0]?.album || albumId;
  const albumArtist = items[0]?.artist || "";
  const albumArt = coverArtUri(serverUrl, items[0]?.coverArtUrl, ALBUM_ART_SIZE * 2);

  function handlePlayTrack(index: number) {
    setQueue(items.map(trackToQueueTrack), index);
  }

  return (
    <View style={[styles.container, { backgroundColor: theme.colors.bg }]}>
      <Stack.Screen
        options={{
          headerShown: true,
          title: albumTitle,
          headerStyle: { backgroundColor: theme.colors.surface },
          headerTintColor: theme.colors.text,
        }}
      />
      {isLoading || isError ? (
        // Checked before the list, or a failed fetch renders as "no tracks"
        // via ListEmptyComponent - a lie the viewer has no way to see through.
        <ScreenState loading={isLoading} error={isError} onRetry={() => void refetch()} />
      ) : (
        <TVFlatList
          data={items}
          keyExtractor={trackKeyExtractor}
          contentContainerStyle={{ padding: 24 }}
          ListHeaderComponent={
            <View style={styles.albumHeader}>
              <View style={[styles.albumArt, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.sm }]}>
                {albumArt ? (
                  <Image
                    source={{ uri: albumArt, headers: authHeaders }}
                    style={{ width: ALBUM_ART_SIZE, height: ALBUM_ART_SIZE, borderRadius: theme.radii.sm }}
                    contentFit="cover"
                  />
                ) : (
                  <Text style={{ fontSize: 48 }}>{"♪"}</Text>
                )}
              </View>
              <View style={{ marginLeft: 24, flex: 1 }}>
                <Text style={[styles.albumTitle, { color: theme.colors.text }]} numberOfLines={2}>
                  {albumTitle}
                </Text>
                <Text style={[styles.albumArtist, { color: theme.colors.textMuted }]} numberOfLines={1}>
                  {albumArtist}
                </Text>
                {items.length > 0 ? (
                  <View style={styles.albumActions}>
                    <FocusableCard
                      onPress={() => handlePlayTrack(0)}
                      accessibilityLabel={t("common.play")}
                      style={[styles.albumAction, { backgroundColor: theme.colors.accent }]}
                    >
                      <Ionicons name="play" size={20} color={theme.colors.onAccent} />
                      <Text style={{ color: theme.colors.onAccent, fontSize: 16, fontWeight: "700" }}>{t("common.play")}</Text>
                    </FocusableCard>
                    <FocusableCard
                      onPress={() => queueTracks(items.map(trackToQueueTrack))}
                      accessibilityLabel={t("media.music.addToQueue")}
                      style={[styles.albumAction, { backgroundColor: theme.colors.surfaceRaised }]}
                    >
                      <Ionicons name="add" size={20} color={theme.colors.text} />
                      <Text style={{ color: theme.colors.text, fontSize: 16, fontWeight: "600" }}>{t("media.music.addToQueue")}</Text>
                    </FocusableCard>
                  </View>
                ) : null}
              </View>
            </View>
          }
          renderItem={({ item, index }) => {
            const isPlaying = !!item.id && item.id === currentTrackId;
            return (
              <View style={styles.trackLine}>
              <FocusableCard
                onPress={() => handlePlayTrack(index)}
                hasTVPreferredFocus={index === 0}
                style={styles.trackRow}
                // The row keeps its size under the remote: grown, it covered its "+".
                focusedStyle={styles.noZoom}
                accessibilityLabel={item.title}
              >
                <Text style={[styles.trackIndex, { color: theme.colors.textMuted }]}>
                  {item.trackNumber || index + 1}
                </Text>
                <View style={{ flex: 1, marginLeft: 16 }}>
                  <Text
                    style={[styles.trackTitle, { color: isPlaying ? theme.colors.accent : theme.colors.text }]}
                    numberOfLines={1}
                  >
                    {item.title || "-"}
                  </Text>
                  <Text style={{ color: theme.colors.textMuted, fontSize: 13 }} numberOfLines={1}>
                    {item.artist || "-"}
                  </Text>
                </View>
                {item.duration ? (
                  <Text style={{ color: theme.colors.textMuted, fontSize: 13 }}>
                    {formatTime(item.duration)}
                  </Text>
                ) : null}
              </FocusableCard>
              <QueueButton
                queued={!!item.id && queuedIds.has(item.id)}
                label={`${t("media.music.addToQueue")}: ${item.title || "-"}`}
                onPress={() => queueTracks([trackToQueueTrack(item)])}
              />
              </View>
            );
          }}
          ListEmptyComponent={
            <View style={styles.center}>
              <Text style={{ color: theme.colors.textMuted, fontSize: 20 }}>{t("media.music.noTracks")}</Text>
            </View>
          }
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1 },
  center: { flex: 1, justifyContent: "center", alignItems: "center", paddingTop: 80 },
  albumHeader: { flexDirection: "row", alignItems: "center", marginBottom: 24 },
  albumArt: { width: ALBUM_ART_SIZE, height: ALBUM_ART_SIZE, justifyContent: "center", alignItems: "center", overflow: "hidden" },
  albumTitle: { fontSize: 24, fontWeight: "700" },
  albumArtist: { fontSize: 17, marginTop: 6 },
  albumActions: { flexDirection: "row", gap: 12, marginTop: 16 },
  albumAction: { flexDirection: "row", alignItems: "center", gap: 8, paddingVertical: 10, paddingHorizontal: 20, borderRadius: 24 },
  trackLine: { flexDirection: "row", alignItems: "center", gap: 12 },
  noZoom: { transform: [{ scale: 1 }] },
  trackRow: { flex: 1, flexDirection: "row", alignItems: "center", paddingVertical: 10, paddingHorizontal: 16 },
  queueButton: { width: 44, height: 44, borderRadius: 22, borderWidth: 2, alignItems: "center", justifyContent: "center" },
  trackIndex: { width: 32, fontSize: 15, textAlign: "center" },
  trackTitle: { fontSize: 17, fontWeight: "600" },
});
