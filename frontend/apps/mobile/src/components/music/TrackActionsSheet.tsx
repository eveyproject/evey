import { View, Text, Pressable, StyleSheet } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import { useTheme } from "../../providers/ThemeProvider";
import { useDemoLock, DEMO_LOCKED_OPACITY } from "../../hooks/useDemoLock";
import { BottomSheet } from "../BottomSheet";
import type { Track } from "./musicTypes";

type IconName = keyof typeof Ionicons.glyphMap;

// Everything a track can be asked, in one sheet. The three ways to line it up
// sit on top as large tiles, the queue one in the accent colour: that is what
// the sheet is opened for most of the time. The rest is a plain list.
export function TrackActionsSheet({
  track,
  onClose,
  onPlayNext,
  onAddToQueue,
  onAddToPlaylist,
  onDownload,
  onGoToAlbum,
  onGoToArtist,
}: {
  track: Track | null;
  onClose: () => void;
  onPlayNext: (track: Track) => void;
  onAddToQueue: (track: Track) => void;
  onAddToPlaylist: (track: Track) => void;
  onDownload: (track: Track) => void;
  onGoToAlbum?: (track: Track) => void;
  onGoToArtist?: (track: Track) => void;
}) {
  const { t } = useTranslation();
  const theme = useTheme();
  // The demo's playlists are the shared account's: that tile is greyed there.
  const { demo, lock } = useDemoLock();
  if (!track) return null;

  const run = (fn: (track: Track) => void) => () => {
    onClose();
    fn(track);
  };

  const tile = (icon: IconName, label: string, onPress: () => void, primary = false, locked = false) => (
    <Pressable
      onPress={onPress}
      accessibilityRole="button"
      accessibilityLabel={label}
      style={[
        styles.tile,
        { backgroundColor: primary ? theme.colors.accent : theme.colors.surfaceRaised, borderRadius: theme.radii.lg },
        locked ? { opacity: DEMO_LOCKED_OPACITY } : null,
      ]}
      {...(locked ? lock : null)}
    >
      <Ionicons name={icon} size={26} color={primary ? theme.colors.onAccent : theme.colors.text} />
      <Text style={[styles.tileLabel, { color: primary ? theme.colors.onAccent : theme.colors.text }]} numberOfLines={2}>
        {label}
      </Text>
    </Pressable>
  );

  const row = (icon: IconName, label: string, onPress: () => void) => (
    <Pressable onPress={onPress} accessibilityRole="button" accessibilityLabel={label} style={styles.row}>
      <Ionicons name={icon} size={22} color={theme.colors.textMuted} />
      <Text style={{ color: theme.colors.text, fontSize: 16 }}>{label}</Text>
    </Pressable>
  );

  return (
    <BottomSheet visible onClose={onClose} title={track.title || "-"}>
      <View style={styles.body}>
        <Text style={{ color: theme.colors.textMuted, fontSize: 13 }} numberOfLines={1}>
          {[track.artist, track.album].filter(Boolean).join(" · ") || "-"}
        </Text>
        <View style={styles.tiles}>
          {tile("play-forward-outline", t("media.music.playNext"), run(onPlayNext))}
          {tile("add", t("media.music.addToQueue"), run(onAddToQueue), true)}
          {tile("albums-outline", t("media.music.addToPlaylist"), run(onAddToPlaylist), false, demo)}
        </View>
        {row("download-outline", t("common.download"), run(onDownload))}
        {onGoToAlbum && !!track.album && row("disc-outline", t("media.music.goToAlbum"), run(onGoToAlbum))}
        {onGoToArtist && !!track.artist && row("person-outline", t("media.music.goToArtist"), run(onGoToArtist))}
      </View>
    </BottomSheet>
  );
}

const styles = StyleSheet.create({
  body: { paddingHorizontal: 16, paddingBottom: 8 },
  tiles: { flexDirection: "row", gap: 10, marginTop: 14, marginBottom: 6 },
  tile: { flex: 1, minHeight: 92, alignItems: "center", justifyContent: "center", gap: 8, paddingHorizontal: 6 },
  tileLabel: { fontSize: 13, fontWeight: "600", textAlign: "center" },
  row: { flexDirection: "row", alignItems: "center", gap: 14, minHeight: 52 },
});
