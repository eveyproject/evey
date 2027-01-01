import { useRef } from "react";
import { Text, Modal, Pressable, StyleSheet } from "react-native";
import { TVScrollView } from "./FocusScroll";
import { formatTime } from "@evey/api";
import { usePlayhead } from "@evey/client";
import { useTranslation } from "react-i18next";
import { useTheme } from "../providers/ThemeProvider";
import { FocusableCard } from "./FocusableCard";
import { findCurrentChapterIndex, type Chapter } from "../hooks/useChapters";
import { FONT_SIZE } from "@evey/theme";

interface ChaptersPickerProps {
  visible: boolean;
  onClose: () => void;
  /** BACK on the remote, when it leads somewhere else than a choice does. */
  onBack?: () => void;
  chapters: Chapter[];
  /** Given by a caller that drives the time itself; the playhead store otherwise. */
  currentTimeMs?: number;
  onSeek: (timeSec: number) => void;
}

export function ChaptersPicker({ visible, onClose, onBack, chapters, currentTimeMs: givenMs, onSeek }: ChaptersPickerProps) {
  const { t } = useTranslation();
  const theme = useTheme();
  const playhead = usePlayhead();
  const activeIndex = findCurrentChapterIndex(chapters, givenMs ?? playhead * 1000);

  // The chapter playing when the list opened takes the focus, once: following
  // the playhead, the claim moved to the next chapter as the film crossed
  // into it and pulled the focus off the row being read.
  const openedOn = useRef<number | null>(null);
  if (!visible) openedOn.current = null;
  else if (openedOn.current === null) openedOn.current = Math.max(activeIndex, 0);

  // A hidden RN Modal keeps its children mounted, so this picker re-rendered
  // on every ~2/s currentTime tick of the player while closed. Render nothing
  // until opened.
  if (!visible) return null;

  return (
    <Modal visible={visible} animationType="fade" transparent onRequestClose={onBack ?? onClose}>
      <Pressable style={styles.backdrop} onPress={onClose} focusable={false}>
        <Pressable
          style={[styles.sheet, { backgroundColor: theme.colors.surface }]}
          onPress={(e) => e.stopPropagation()}
          focusable={false}
        >
          <Text style={[styles.title, { color: theme.colors.text }]}>
            {t("player.controls.chapters", "Chapters")}
          </Text>
          <TVScrollView style={styles.scroll} contentContainerStyle={styles.list}>
            {chapters.map((ch, i) => {
              const startSec = ch.startTimeMs / 1000;
              const active = i === activeIndex;
              const label = ch.title || t("media.chapter", { number: i + 1, defaultValue: `Chapter ${i + 1}` });
              return (
                <FocusableCard
                  key={ch.startTimeMs}
                  hasTVPreferredFocus={i === openedOn.current}
                  onPress={() => {
                    onSeek(startSec);
                    onClose();
                  }}
                  accessibilityLabel={active ? `${label}, ${t("common.selected", "selected")}` : label}
                  accessibilityState={{ selected: active }}
                  style={[styles.row, { borderBottomColor: theme.colors.border }]}
                >
                  <Text style={[styles.timestamp, { color: theme.colors.textMuted }]}>{formatTime(startSec)}</Text>
                  <Text style={[styles.label, { color: active ? theme.colors.accent : theme.colors.text }]} numberOfLines={1}>
                    {label}
                  </Text>
                  {active && <Text style={[styles.check, { color: theme.colors.accent }]}>{"✓"}</Text>}
                </FocusableCard>
              );
            })}
          </TVScrollView>
        </Pressable>
      </Pressable>
    </Modal>
  );
}

const LIST_INSET = 16;

const styles = StyleSheet.create({
  backdrop: {
    flex: 1,
    justifyContent: "center",
    alignItems: "center",
    backgroundColor: "rgba(0,0,0,0.7)",
  },
  sheet: {
    borderRadius: 16,
    padding: 24,
    minWidth: 440,
    maxWidth: 600,
    // A share of the screen, not a fixed height: at the largest interface
    // size the sheet was taller than the screen.
    maxHeight: "88%",
  },
  title: {
    fontSize: FONT_SIZE.xl,
    fontWeight: "600",
    textAlign: "center",
    marginBottom: 16,
  },
  scroll: { flexGrow: 0, flexShrink: 1, marginHorizontal: -LIST_INSET },
  // Room for the focused row's zoom and ring inside the scroller's own edges.
  list: {
    gap: 4,
    paddingHorizontal: LIST_INSET,
    paddingVertical: 6,
  },
  row: {
    flexDirection: "row",
    alignItems: "center",
    paddingVertical: 9,
    paddingHorizontal: 16,
    borderRadius: 8,
    gap: 10,
  },
  timestamp: {
    fontSize: FONT_SIZE.sm,
    fontVariant: ["tabular-nums"],
    width: 60,
  },
  label: {
    fontSize: FONT_SIZE.base,
    flex: 1,
  },
  check: {
    fontSize: FONT_SIZE.lg,
    fontWeight: "600",
    marginLeft: 12,
  },
});
