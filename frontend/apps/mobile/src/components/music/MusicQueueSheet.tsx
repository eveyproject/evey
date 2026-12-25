import { useMemo, useRef, useState } from "react";
import {
  View,
  Text,
  TextInput,
  Pressable,
  ScrollView,
  Modal,
  Animated,
  PanResponder,
  StyleSheet,
} from "react-native";
import { Image } from "expo-image";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { formatDurationSec } from "@evey/api";
import { toast } from "@evey/store";
import { useTheme } from "../../providers/ThemeProvider";
import { useServerUrl } from "../../hooks/useServerUrl";
import { useAuthHeaders } from "../../hooks/useAuthenticatedImage";
import { useDemoLock, DEMO_LOCKED_OPACITY } from "../../hooks/useDemoLock";
import { useMusicQueueStore, type QueueTrack } from "../../stores/musicQueue";
import { useMusicQueueUi } from "../../stores/musicQueueUi";
import { useCreatePlaylist, useAddToPlaylist } from "../../api/playlists";
import { QUEUE_ROW_HEIGHT, dragShift, dragTargetIndex } from "./queueDrag";

const REMOVE_AT = -96;

function QueueRow({
  track,
  artUri,
  authHeaders,
  shift,
  lifted,
  dy,
  onPlay,
  onRemove,
  onDragStart,
  onDragMove,
  onDragEnd,
  onStep,
}: {
  track: QueueTrack;
  artUri?: string;
  authHeaders?: Record<string, string>;
  shift: number;
  lifted: boolean;
  dy: number;
  onPlay: () => void;
  onRemove: () => void;
  onDragStart: () => void;
  onDragMove: (dy: number) => void;
  onDragEnd: (dy: number) => void;
  onStep: (by: number) => void;
}) {
  const { t } = useTranslation();
  const theme = useTheme();
  const x = useRef(new Animated.Value(0)).current;
  const [swiping, setSwiping] = useState(false);
  // The responders are built once; they reach the latest callbacks through
  // this ref, or a row would keep moving the index it had when it mounted.
  const live = useRef({ onRemove, onDragStart, onDragMove, onDragEnd });
  live.current = { onRemove, onDragStart, onDragMove, onDragEnd };

  const swipe = useMemo(
    () =>
      PanResponder.create({
        onMoveShouldSetPanResponder: (_, g) => g.dx < -12 && Math.abs(g.dx) > Math.abs(g.dy) * 1.5,
        onPanResponderGrant: () => setSwiping(true),
        onPanResponderMove: (_, g) => x.setValue(Math.min(0, g.dx)),
        onPanResponderRelease: (_, g) => {
          if (g.dx < REMOVE_AT) {
            Animated.timing(x, { toValue: -500, duration: 140, useNativeDriver: true }).start(() => {
              x.setValue(0);
              setSwiping(false);
              live.current.onRemove();
            });
          } else {
            Animated.spring(x, { toValue: 0, useNativeDriver: true }).start(() => setSwiping(false));
          }
        },
        onPanResponderTerminate: () =>
          Animated.spring(x, { toValue: 0, useNativeDriver: true }).start(() => setSwiping(false)),
      }),
    [x],
  );

  const handle = useMemo(
    () =>
      PanResponder.create({
        onStartShouldSetPanResponder: () => true,
        onPanResponderTerminationRequest: () => false,
        onPanResponderGrant: () => live.current.onDragStart(),
        onPanResponderMove: (_, g) => live.current.onDragMove(g.dy),
        onPanResponderRelease: (_, g) => live.current.onDragEnd(g.dy),
        onPanResponderTerminate: (_, g) => live.current.onDragEnd(g.dy),
      }),
    [],
  );

  return (
    <View
      style={[
        styles.rowSlot,
        { transform: [{ translateY: lifted ? dy : shift }], zIndex: lifted ? 2 : 0, elevation: lifted ? 6 : 0 },
      ]}
    >
      {/* Mounted only while the row slides, or its edge shows around a row at rest. */}
      {swiping ? (
        <View style={[styles.removeBack, { backgroundColor: theme.colors.danger }]}>
          <Ionicons name="trash-outline" size={20} color={theme.colors.onDanger} />
        <Text style={{ color: theme.colors.onDanger, fontWeight: "700", fontSize: 14 }}>{t("common.remove", "Remove")}</Text>
        </View>
      ) : null}
      <Animated.View
        {...swipe.panHandlers}
        style={[
          styles.row,
          {
            transform: [{ translateX: x }],
            backgroundColor: lifted ? theme.colors.surfaceRaised : theme.colors.bg,
            borderBottomColor: theme.colors.border,
            borderRadius: lifted ? theme.radii.md : 0,
          },
        ]}
      >
        <Pressable
          onPress={onPlay}
          style={styles.rowBody}
          accessibilityRole="button"
          accessibilityLabel={[track.title, track.artist].filter(Boolean).join(", ")}
          accessibilityActions={[{ name: "delete", label: t("media.music.removeFromQueue") }]}
          onAccessibilityAction={(e) => {
            if (e.nativeEvent.actionName === "delete") onRemove();
          }}
        >
          {artUri ? (
            <Image source={{ uri: artUri, headers: authHeaders }} style={styles.art} contentFit="cover" />
          ) : (
            <View style={[styles.art, { backgroundColor: theme.colors.surfaceRaised, alignItems: "center", justifyContent: "center" }]}>
              <Ionicons name="musical-notes" size={18} color={theme.colors.textMuted} />
            </View>
          )}
          <View style={{ flex: 1, minWidth: 0 }}>
            <Text style={{ color: theme.colors.text, fontSize: 15, fontWeight: "600" }} numberOfLines={1}>{track.title || "-"}</Text>
            <Text style={{ color: theme.colors.textMuted, fontSize: 13 }} numberOfLines={1}>{track.artist || "-"}</Text>
          </View>
        </Pressable>
        <View
          {...handle.panHandlers}
          style={styles.handle}
          accessible
          accessibilityRole="adjustable"
          accessibilityLabel={t("media.music.moveInQueue", { title: track.title || "-" })}
          accessibilityActions={[{ name: "increment" }, { name: "decrement" }]}
          onAccessibilityAction={(e) => {
            if (e.nativeEvent.actionName === "increment") onStep(1);
            if (e.nativeEvent.actionName === "decrement") onStep(-1);
          }}
        >
          <Ionicons name="reorder-two" size={28} color={theme.colors.text} />
        </View>
      </Animated.View>
    </View>
  );
}

// The queue as its own screen: what plays, what comes next, and the three
// things the browser's queue panel does with a pointer - move a track, take it
// out, keep the lot as a playlist - done with a thumb. Mounted once, by the
// mini player, and opened from there or from the music tab.
export function MusicQueueSheet() {
  const { t } = useTranslation();
  const theme = useTheme();
  const insets = useSafeAreaInsets();
  const serverUrl = useServerUrl();
  const authHeaders = useAuthHeaders();
  const open = useMusicQueueUi((s) => s.open);
  const setOpen = useMusicQueueUi((s) => s.setOpen);

  const queue = useMusicQueueStore((s) => s.queue);
  const currentIndex = useMusicQueueStore((s) => s.currentIndex);
  const isPlaying = useMusicQueueStore((s) => s.isPlaying);
  const shuffle = useMusicQueueStore((s) => s.shuffle);
  const playTrack = useMusicQueueStore((s) => s.playTrack);
  const removeFromQueue = useMusicQueueStore((s) => s.removeFromQueue);
  const moveInQueue = useMusicQueueStore((s) => s.moveInQueue);
  const clearUpcoming = useMusicQueueStore((s) => s.clearUpcoming);
  const togglePlay = useMusicQueueStore((s) => s.togglePlay);
  const toggleShuffle = useMusicQueueStore((s) => s.toggleShuffle);
  const next = useMusicQueueStore((s) => s.next);
  const previous = useMusicQueueStore((s) => s.previous);

  const createPlaylist = useCreatePlaylist();
  const addToPlaylist = useAddToPlaylist();
  // The demo's playlists are the shared account's: saving is greyed there.
  const { demo, lock } = useDemoLock();
  const [naming, setNaming] = useState(false);
  const [name, setName] = useState("");
  const [saving, setSaving] = useState(false);
  const [drag, setDrag] = useState<{ from: number; dy: number } | null>(null);

  if (!open) return null;

  const current = currentIndex >= 0 && currentIndex < queue.length ? queue[currentIndex] : null;
  const base = currentIndex + 1;
  const upcoming = queue.slice(base);
  const total = queue.reduce((sum, tr) => sum + (tr.duration || 0), 0);
  const art = (tr: QueueTrack) => (serverUrl ? `${serverUrl}/api/v1/music/tracks/${tr.id}/art?w=132` : undefined);
  const dragTo = drag ? dragTargetIndex(drag.from, drag.dy, upcoming.length) : -1;

  const close = () => {
    setNaming(false);
    setOpen(false);
  };

  async function save() {
    const wanted = name.trim();
    if (!wanted || saving) return;
    setSaving(true);
    try {
      const created = await createPlaylist.mutateAsync({ name: wanted, type: "manual" });
      // One call per track, in queue order: the server keeps the order they
      // arrive in.
      for (const tr of queue) {
        await addToPlaylist.mutateAsync({ playlistId: created.id, mediaItemId: tr.id, mediaType: "music" });
      }
      toast.success(t("media.music.queueSaved", { name: wanted }));
      setNaming(false);
      setName("");
    } catch {
      toast.error(t("media.playlist.createError"));
    } finally {
      setSaving(false);
    }
  }

  const pill = (label: string, onPress: () => void, icon?: keyof typeof Ionicons.glyphMap, locked = false) => (
    <Pressable
      onPress={onPress}
      accessibilityRole="button"
      accessibilityLabel={label}
      hitSlop={6}
      style={[styles.pill, { backgroundColor: theme.colors.surfaceRaised }, locked ? { opacity: DEMO_LOCKED_OPACITY } : null]}
      {...(locked ? lock : null)}
    >
      {icon && <Ionicons name={icon} size={16} color={theme.colors.text} />}
      <Text style={{ color: theme.colors.text, fontSize: 14, fontWeight: "700" }}>{label}</Text>
    </Pressable>
  );

  return (
    <Modal visible animationType="slide" onRequestClose={close} statusBarTranslucent>
      <View style={[styles.root, { backgroundColor: theme.colors.bg, paddingTop: insets.top + 8, paddingLeft: insets.left, paddingRight: insets.right }]} testID="music-queue-sheet">
        <View style={styles.header}>
          <Pressable onPress={close} hitSlop={10} accessibilityRole="button" accessibilityLabel={t("common.close", "Close")}>
            <Ionicons name="chevron-down" size={28} color={theme.colors.text} />
          </Pressable>
          <View style={{ flex: 1, minWidth: 0 }}>
            <Text style={{ color: theme.colors.text, fontSize: 24, fontWeight: "800" }}>{t("media.music.queue")}</Text>
            <Text style={{ color: theme.colors.textMuted, fontSize: 13 }} numberOfLines={1}>
              {[t("media.music.trackCount", { count: queue.length }), formatDurationSec(total)].filter(Boolean).join(" · ")}
            </Text>
          </View>
          {queue.length > 0 && pill(t("common.save"), () => setNaming((v) => !v), "save-outline", demo)}
          {upcoming.length > 0 && pill(t("common.clear"), clearUpcoming)}
        </View>

        {naming && (
          <View style={[styles.nameRow, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}>
            <TextInput
              value={name}
              onChangeText={setName}
              autoFocus
              placeholder={t("media.music.createPlaylistPrompt")}
              placeholderTextColor={theme.colors.textMuted}
              returnKeyType="done"
              onSubmitEditing={() => { void save(); }}
              style={{ flex: 1, color: theme.colors.text, fontSize: 15, paddingVertical: 10 }}
            />
            <Pressable
              onPress={() => { void save(); }}
              disabled={!name.trim() || saving}
              accessibilityRole="button"
              accessibilityLabel={t("media.music.saveQueueAsPlaylist")}
              style={[styles.pill, { backgroundColor: theme.colors.accent, opacity: !name.trim() || saving ? 0.5 : 1 }]}
            >
              <Text style={{ color: theme.colors.onAccent, fontSize: 14, fontWeight: "700" }}>{t("media.music.saveQueueAsPlaylist")}</Text>
            </Pressable>
          </View>
        )}

        {current && (
          <View style={[styles.now, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.lg }]}>
            {art(current) ? (
              <Image source={{ uri: art(current), headers: authHeaders }} style={styles.nowArt} contentFit="cover" />
            ) : (
              <View style={[styles.nowArt, { backgroundColor: theme.colors.surfaceRaised }]} />
            )}
            <View style={{ flex: 1, minWidth: 0 }}>
              <Text style={{ color: theme.colors.accent, fontSize: 11, fontWeight: "700", letterSpacing: 1, textTransform: "uppercase" }}>
                {t("player.nowPlaying")}
              </Text>
              <Text style={{ color: theme.colors.text, fontSize: 16, fontWeight: "700" }} numberOfLines={1}>{current.title || "-"}</Text>
              <Text style={{ color: theme.colors.textMuted, fontSize: 13 }} numberOfLines={1}>{current.artist || "-"}</Text>
            </View>
          </View>
        )}

        {upcoming.length === 0 ? (
          <View style={styles.empty}>
            <View style={[styles.emptyIcon, { backgroundColor: theme.colors.surface }]}>
              <Ionicons name="list" size={40} color={theme.colors.textMuted} />
            </View>
            <Text style={{ color: theme.colors.text, fontSize: 20, fontWeight: "700", textAlign: "center" }}>{t("media.music.queueEmptyTitle")}</Text>
            <Text style={{ color: theme.colors.textMuted, fontSize: 15, lineHeight: 22, textAlign: "center" }}>{t("media.music.queueEmptyHint")}</Text>
          </View>
        ) : (
          <>
            <View style={styles.label}>
              <Text style={{ color: theme.colors.textMuted, fontSize: 12, fontWeight: "700", letterSpacing: 1, textTransform: "uppercase" }}>
                {t("media.music.nextUp")}
              </Text>
              <Text style={{ color: theme.colors.textMuted, fontSize: 12, flexShrink: 1 }} numberOfLines={1}>{t("media.music.queueGestureHint")}</Text>
            </View>
            <ScrollView scrollEnabled={!drag} contentContainerStyle={{ paddingBottom: 16 }}>
              {upcoming.map((tr, i) => (
                <QueueRow
                  key={tr.id}
                  track={tr}
                  artUri={art(tr)}
                  authHeaders={authHeaders}
                  lifted={drag?.from === i}
                  dy={drag?.from === i ? drag.dy : 0}
                  shift={drag ? dragShift(i, drag.from, dragTo) : 0}
                  onPlay={() => playTrack(base + i)}
                  onRemove={() => removeFromQueue(base + i)}
                  onDragStart={() => setDrag({ from: i, dy: 0 })}
                  onDragMove={(dy) => setDrag({ from: i, dy })}
                  onDragEnd={(dy) => {
                    setDrag(null);
                    moveInQueue(base + i, base + dragTargetIndex(i, dy, upcoming.length));
                  }}
                  onStep={(by) => moveInQueue(base + i, base + Math.max(0, Math.min(upcoming.length - 1, i + by)))}
                />
              ))}
            </ScrollView>
          </>
        )}

        <View style={[styles.dock, { backgroundColor: theme.colors.surface, borderTopColor: theme.colors.border, paddingBottom: Math.max(12, insets.bottom) }]}>
          <Pressable onPress={toggleShuffle} hitSlop={10} accessibilityRole="button" accessibilityLabel={t("media.music.shuffle")} accessibilityState={{ selected: shuffle }}>
            <Ionicons name="shuffle" size={26} color={shuffle ? theme.colors.accent : theme.colors.textMuted} />
          </Pressable>
          <Pressable onPress={previous} hitSlop={10} accessibilityRole="button" accessibilityLabel={t("mobile.music.previousTrack")}>
            <Ionicons name="play-skip-back" size={28} color={theme.colors.text} />
          </Pressable>
          <Pressable
            onPress={togglePlay}
            accessibilityRole="button"
            accessibilityLabel={isPlaying ? t("player.controls.pause") : t("player.controls.play")}
            style={[styles.playBtn, { backgroundColor: theme.colors.accent }]}
          >
            <Ionicons name={isPlaying ? "pause" : "play"} size={28} color={theme.colors.onAccent} />
          </Pressable>
          <Pressable onPress={next} hitSlop={10} accessibilityRole="button" accessibilityLabel={t("mobile.music.nextTrack")}>
            <Ionicons name="play-skip-forward" size={28} color={theme.colors.text} />
          </Pressable>
          <View style={{ width: 26 }} />
        </View>
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  header: { flexDirection: "row", alignItems: "center", gap: 10, paddingHorizontal: 16, paddingBottom: 8 },
  pill: { flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: 14, minHeight: 38, borderRadius: 19 },
  nameRow: { flexDirection: "row", alignItems: "center", gap: 8, marginHorizontal: 16, marginBottom: 8, paddingLeft: 12, paddingRight: 6, paddingVertical: 4 },
  now: { flexDirection: "row", alignItems: "center", gap: 12, marginHorizontal: 16, marginTop: 4, padding: 10 },
  nowArt: { width: 56, height: 56, borderRadius: 10 },
  label: { flexDirection: "row", justifyContent: "space-between", alignItems: "center", gap: 12, paddingHorizontal: 16, marginTop: 16, marginBottom: 4 },
  rowSlot: { height: QUEUE_ROW_HEIGHT, justifyContent: "center" },
  removeBack: { ...StyleSheet.absoluteFill, flexDirection: "row", alignItems: "center", justifyContent: "flex-end", gap: 8, paddingRight: 22 },
  row: { height: QUEUE_ROW_HEIGHT, flexDirection: "row", alignItems: "center", paddingLeft: 16, borderBottomWidth: StyleSheet.hairlineWidth },
  rowBody: { flex: 1, flexDirection: "row", alignItems: "center", gap: 12, minWidth: 0 },
  art: { width: 44, height: 44, borderRadius: 8 },
  handle: { width: 60, height: QUEUE_ROW_HEIGHT, alignItems: "center", justifyContent: "center" },
  empty: { flex: 1, alignItems: "center", justifyContent: "center", gap: 12, paddingHorizontal: 36 },
  emptyIcon: { width: 96, height: 96, borderRadius: 48, alignItems: "center", justifyContent: "center" },
  dock: { flexDirection: "row", alignItems: "center", justifyContent: "center", gap: 34, paddingTop: 12, borderTopWidth: StyleSheet.hairlineWidth },
  playBtn: { width: 54, height: 54, borderRadius: 27, alignItems: "center", justifyContent: "center" },
});
