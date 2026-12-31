import { Text, Modal, Pressable, StyleSheet } from "react-native";
import { useTranslation } from "react-i18next";
import { TVScrollView } from "./FocusScroll";
import { useTheme } from "../providers/ThemeProvider";
import { FocusableCard } from "./FocusableCard";
import { FONT_SIZE } from "@evey/theme";
import { formatChannelLayout, tagAudioTrackLabel } from "@evey/api";

// The track shapes every player lists: one definition in @evey/api.
export type { PlayerAudioStream as AudioStream } from "@evey/api";
import type { PlayerAudioStream as AudioStream } from "@evey/api";

interface AudioTrackPickerProps {
  visible: boolean;
  onClose: () => void;
  /** BACK on the remote, when it leads somewhere else than a choice does. */
  onBack?: () => void;
  streams: AudioStream[];
  currentIndex: number;
  onSelect: (index: number) => void;
}

function formatLabel(s: AudioStream): string {
  const lang = s.language ?? "Unknown";
  const detail = s.title ?? formatChannelLayout(s.channels);
  return detail ? `${lang} - ${detail}` : lang;
}

export function AudioTrackPicker({ visible, onClose, onBack, streams, currentIndex, onSelect }: AudioTrackPickerProps) {
  const { t } = useTranslation();
  const theme = useTheme();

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
          <Text style={[styles.title, { color: theme.colors.text }]}>{t("player.settings.audio")}</Text>
          <TVScrollView style={styles.scroll} contentContainerStyle={styles.list}>
            {streams.map((s) => {
              const active = s.index === currentIndex;
              const label = tagAudioTrackLabel(formatLabel(s), s, (k) => t(k));
              return (
                <FocusableCard
                  key={s.index}
                  hasTVPreferredFocus={active}
                  onPress={() => {
                    onSelect(s.index);
                    onClose();
                  }}
                  accessibilityLabel={active ? `${label}, ${t("common.selected", "selected")}` : label}
                  accessibilityState={{ selected: active }}
                  style={[styles.row, { borderBottomColor: theme.colors.border }]}
                >
                  <Text style={[styles.label, { color: active ? theme.colors.accent : theme.colors.text }]}>{label}</Text>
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
    minWidth: 400,
    // A file with many tracks: the list scrolls inside the sheet, which used to
    // grow past both edges of the screen.
    maxHeight: "88%",
    maxWidth: 560,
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
    justifyContent: "space-between",
    paddingVertical: 9,
    paddingHorizontal: 16,
    borderRadius: 8,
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
