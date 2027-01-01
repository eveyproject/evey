import { useEffect, useRef, useState } from "react";
import { View, Text, Modal, TextInput, StyleSheet, type ViewInstance } from "react-native";
import { TVScrollView, RevealPressable } from "./FocusScroll";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import { formatDurationSec } from "@evey/api";
import { FONT_SIZE, ICON_SIZE } from "@evey/theme";
import { suggestQueueName, uniquePlaylistName, useDemoStore } from "@evey/store";
import { useMusicQueueStore, type QueueTrack } from "../stores/musicQueue";
import { useSaveQueue } from "../lib/useSaveQueue";
import { useTheme } from "../providers/ThemeProvider";
import { FocusableCard } from "./FocusableCard";
import { ToastContainer } from "./ToastContainer";

// A list row keeps its size under the remote: grown, it covered the buttons
// beside it and slid under the panel's edge.
const NO_ZOOM = { transform: [{ scale: 1 }] };

function IconButton({ name, label, onPress, disabled, focusRequest }: {
  name: keyof typeof Ionicons.glyphMap;
  label: string;
  onPress: () => void;
  disabled?: boolean;
  // Bumped to put the remote here after mount; 0 or unset never asks.
  focusRequest?: number;
}) {
  const theme = useTheme();
  const [focused, setFocused] = useState(false);
  const ref = useRef<ViewInstance>(null);
  useEffect(() => {
    if (!focusRequest) return;
    (ref.current as unknown as { requestTVFocus?: () => void } | null)?.requestTVFocus?.();
  }, [focusRequest]);
  return (
    <RevealPressable
      ref={ref}
      onPress={onPress}
      disabled={disabled}
      focusable={!disabled}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={disabled ? { disabled: true } : undefined}
      style={[styles.iconButton, { backgroundColor: focused ? theme.colors.accent : theme.colors.surfaceRaised, opacity: disabled ? 0.3 : 1 }]}
    >
      <Ionicons name={name} size={ICON_SIZE.lg} color={focused ? theme.colors.onAccent : theme.colors.text} />
    </RevealPressable>
  );
}

function Row({ track, first, last, preferred, removeFocusRequest, onPlay, onUp, onDown, onRemove }: {
  track: QueueTrack;
  first: boolean;
  last: boolean;
  preferred: boolean;
  removeFocusRequest: number;
  onPlay: () => void;
  onUp: () => void;
  onDown: () => void;
  onRemove: () => void;
}) {
  const theme = useTheme();
  const { t } = useTranslation();
  const title = track.title || "-";
  return (
    <View style={styles.row}>
      <FocusableCard
        onPress={onPlay}
        hasTVPreferredFocus={preferred}
        accessibilityLabel={[title, track.artist].filter(Boolean).join(", ")}
        style={styles.rowMain}
        focusedStyle={NO_ZOOM}
      >
        <Text numberOfLines={1} style={{ color: theme.colors.text, fontSize: FONT_SIZE.base, fontWeight: "600" }}>{title}</Text>
        <Text numberOfLines={1} style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.sm }}>{track.artist || "-"}</Text>
      </FocusableCard>
      {/* The remote has no drag: a row carries its own up, down and remove,
          one press to the right. A moved row keeps the focus, so the same
          button walks it all the way. */}
      <IconButton name="arrow-up" label={`${t("media.syncplay.moveUp")}: ${title}`} onPress={onUp} disabled={first} />
      <IconButton name="arrow-down" label={`${t("media.syncplay.moveDown")}: ${title}`} onPress={onDown} disabled={last} />
      <IconButton name="close" label={`${t("media.music.removeFromQueue")}: ${title}`} onPress={onRemove} focusRequest={removeFocusRequest} />
    </View>
  );
}

// The queue on the television: what plays, what comes next, and the browser
// queue's three edits (move, remove, clear) done with a remote. Opened from
// the music bar.
export function TVMusicQueue({ visible, onClose }: { visible: boolean; onClose: () => void }) {
  const theme = useTheme();
  const { t } = useTranslation();
  const queue = useMusicQueueStore((s) => s.queue);
  const currentIndex = useMusicQueueStore((s) => s.currentIndex);
  const playTrack = useMusicQueueStore((s) => s.playTrack);
  const moveInQueue = useMusicQueueStore((s) => s.moveInQueue);
  const removeFromQueue = useMusicQueueStore((s) => s.removeFromQueue);
  const clearUpcoming = useMusicQueueStore((s) => s.clearUpcoming);
  // The row that opens under the remote is chosen once: were it "the first
  // row", a track moved to the top would claim the focus from its own button.
  const firstId = useRef(queue[currentIndex + 1]?.id);
  const [heir, setHeir] = useState<{ id: string | null; n: number }>({ id: "", n: 0 });
  // Saving asks for a name, and a television has no keyboard at hand: the
  // name is offered (the album or the artist the tracks share), the remote
  // lands on the confirm button, and the field is there for who wants another.
  const { save, saving, taken } = useSaveQueue();
  // The demo's playlists are the shared account's: no saving there.
  const demo = useDemoStore((s) => s.demoMode);
  const [naming, setNaming] = useState(false);
  const [name, setName] = useState("");
  const [saveFocus, setSaveFocus] = useState(0);
  const [fieldFocused, setFieldFocused] = useState(false);

  // A hidden Modal keeps its children mounted: nothing until it opens.
  if (!visible) return null;

  const current = currentIndex >= 0 && currentIndex < queue.length ? queue[currentIndex] : null;
  const base = currentIndex + 1;
  const upcoming = queue.slice(base);

  const remove = (i: number) => {
    // The pressed button leaves with its row: the remote goes to the row that
    // takes its place, or to Close when it was the last. Left alone, it lands
    // on Clear, one press away from emptying the queue.
    const next = upcoming[i + 1] ?? upcoming[i - 1];
    removeFromQueue(base + i);
    setHeir((h) => ({ id: next ? next.id : null, n: h.n + 1 }));
  };
  const total = queue.reduce((sum, tr) => sum + (tr.duration || 0), 0);

  const startNaming = () => {
    setName(uniquePlaylistName(suggestQueueName(queue) || t("media.music.queue"), taken));
    setNaming(true);
  };
  const stopNaming = () => {
    setNaming(false);
    setSaveFocus((n) => n + 1);
  };
  const confirm = async () => {
    if (saving) return;
    if (await save(name, queue)) stopNaming();
  };

  return (
    <Modal visible animationType="fade" transparent onRequestClose={naming ? stopNaming : onClose}>
      <View style={styles.backdrop}>
        <View style={[styles.panel, { backgroundColor: theme.colors.surface, borderLeftColor: theme.colors.border }]}>
          <View style={styles.head}>
            <View style={{ flex: 1, minWidth: 0 }}>
              <Text style={{ color: theme.colors.text, fontSize: FONT_SIZE["2xl"], fontWeight: "700" }}>{t("media.music.queue")}</Text>
              <Text style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.sm }}>
                {t("media.music.trackCount", { count: queue.length })}
                {total > 0 ? ` · ${formatDurationSec(total)}` : ""}
              </Text>
            </View>
            {queue.length > 0 && !demo ? (
              <FocusableCard onPress={startNaming} focusRequest={saveFocus} accessibilityLabel={t("media.music.saveQueueAsPlaylist")} style={[styles.pill, { backgroundColor: theme.colors.surfaceRaised }]}>
                <Text style={{ color: theme.colors.text, fontSize: FONT_SIZE.base, fontWeight: "600" }}>{t("common.save")}</Text>
              </FocusableCard>
            ) : null}
            {upcoming.length > 0 ? (
              <FocusableCard onPress={() => { clearUpcoming(); setHeir((h) => ({ id: null, n: h.n + 1 })); }} accessibilityLabel={t("media.syncplay.clearQueue")} style={[styles.pill, { backgroundColor: theme.colors.surfaceRaised }]}>
                <Text style={{ color: theme.colors.text, fontSize: FONT_SIZE.base, fontWeight: "600" }}>{t("common.clear")}</Text>
              </FocusableCard>
            ) : null}
            <FocusableCard onPress={onClose} hasTVPreferredFocus={upcoming.length === 0} focusRequest={heir.id === null ? heir.n : 0} accessibilityLabel={t("common.close")} style={[styles.pill, { backgroundColor: theme.colors.surfaceRaised }]}>
              <Text style={{ color: theme.colors.text, fontSize: FONT_SIZE.base, fontWeight: "600" }}>{t("common.close")}</Text>
            </FocusableCard>
          </View>

          {naming ? (
            <View style={[styles.save, { borderColor: theme.colors.border }]}>
              <Text style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.xs, fontWeight: "700", letterSpacing: 1 }}>{t("media.music.createPlaylistPrompt").toUpperCase()}</Text>
              <TextInput
                value={name}
                onChangeText={setName}
                placeholder={t("media.music.createPlaylistPrompt")}
                placeholderTextColor={theme.colors.textMuted}
                accessibilityLabel={t("media.music.createPlaylistPrompt")}
                autoCorrect={false}
                onFocus={() => setFieldFocused(true)}
                onBlur={() => setFieldFocused(false)}
                style={[styles.input, { backgroundColor: theme.colors.surfaceRaised, color: theme.colors.text, borderColor: fieldFocused ? theme.colors.accent : "transparent" }]}
              />
              <View style={styles.saveActions}>
                <FocusableCard onPress={() => void confirm()} hasTVPreferredFocus disabled={saving} ringColor={theme.colors.text} accessibilityLabel={t("media.music.saveQueueAsPlaylist")} style={[styles.pill, { backgroundColor: theme.colors.accent }]}>
                  <Text style={{ color: theme.colors.onAccent, fontSize: FONT_SIZE.base, fontWeight: "700" }}>{t("media.music.saveQueueAsPlaylist")}</Text>
                </FocusableCard>
                <FocusableCard onPress={stopNaming} accessibilityLabel={t("common.cancel")} style={[styles.pill, { backgroundColor: theme.colors.surfaceRaised }]}>
                  <Text style={{ color: theme.colors.text, fontSize: FONT_SIZE.base, fontWeight: "600" }}>{t("common.cancel")}</Text>
                </FocusableCard>
              </View>
            </View>
          ) : null}

          {current ? (
            <View style={[styles.now, { backgroundColor: theme.colors.surfaceRaised }]}>
              <Text style={{ color: theme.colors.accent, fontSize: FONT_SIZE.xs, fontWeight: "700", letterSpacing: 1 }}>{t("player.nowPlaying").toUpperCase()}</Text>
              <Text numberOfLines={1} style={{ color: theme.colors.text, fontSize: FONT_SIZE.lg, fontWeight: "700" }}>{current.title || "-"}</Text>
              <Text numberOfLines={1} style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.sm }}>{current.artist || "-"}</Text>
            </View>
          ) : null}

          {upcoming.length === 0 ? (
            <View style={styles.empty}>
              <Ionicons name="list" size={ICON_SIZE["2xl"]} color={theme.colors.textMuted} />
              <Text style={{ color: theme.colors.text, fontSize: FONT_SIZE.lg, fontWeight: "700", textAlign: "center" }}>{t("media.music.queueEmptyTitle")}</Text>
              <Text style={{ color: theme.colors.textMuted, fontSize: FONT_SIZE.base, textAlign: "center" }}>{t("media.music.queueEmptyHintTv")}</Text>
            </View>
          ) : (
            <>
              <Text style={[styles.label, { color: theme.colors.textMuted }]}>{t("media.music.nextUp").toUpperCase()}</Text>
              <TVScrollView contentContainerStyle={{ paddingBottom: 24 }}>
                {upcoming.map((tr, i) => (
                  <Row
                    key={tr.id}
                    track={tr}
                    first={i === 0}
                    last={i === upcoming.length - 1}
                    preferred={tr.id === firstId.current}
                    onPlay={() => playTrack(base + i)}
                    onUp={() => moveInQueue(base + i, base + i - 1)}
                    onDown={() => moveInQueue(base + i, base + i + 1)}
                    removeFocusRequest={heir.id === tr.id ? heir.n : 0}
                    onRemove={() => remove(i)}
                  />
                ))}
              </TVScrollView>
            </>
          )}
        </View>
        {/* The root layout's toasts sit under a modal: the panel shows its own,
            at the same place, so "saved" and "removed" are read. */}
        <ToastContainer />
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  backdrop: { flex: 1, flexDirection: "row", justifyContent: "flex-end", backgroundColor: "rgba(0,0,0,0.6)" },
  panel: { width: 620, paddingHorizontal: 28, paddingTop: 28, borderLeftWidth: StyleSheet.hairlineWidth },
  head: { flexDirection: "row", alignItems: "center", gap: 12, marginBottom: 16 },
  pill: { paddingVertical: 10, paddingHorizontal: 18, borderRadius: 22 },
  save: { borderRadius: 12, borderWidth: 1, paddingVertical: 14, paddingHorizontal: 16, gap: 10, marginBottom: 16 },
  saveActions: { flexDirection: "row", gap: 12 },
  input: { borderRadius: 10, borderWidth: 2, paddingVertical: 10, paddingHorizontal: 14, fontSize: FONT_SIZE.base },
  now: { borderRadius: 12, paddingVertical: 12, paddingHorizontal: 16, gap: 2 },
  label: { fontSize: FONT_SIZE.xs, fontWeight: "700", letterSpacing: 1, marginTop: 20, marginBottom: 8 },
  row: { flexDirection: "row", alignItems: "center", gap: 8, marginBottom: 6 },
  rowMain: { flex: 1, minWidth: 0, paddingVertical: 8, paddingHorizontal: 14, borderRadius: 10 },
  iconButton: { width: 46, height: 46, borderRadius: 23, alignItems: "center", justifyContent: "center" },
  empty: { flex: 1, alignItems: "center", justifyContent: "center", gap: 10, paddingHorizontal: 32 },
});
