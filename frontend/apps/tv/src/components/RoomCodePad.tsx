import { useCallback, useState } from "react";
import { View, Text, ActivityIndicator, StyleSheet } from "react-native";
import { useTranslation } from "react-i18next";
import { useTheme } from "../providers/ThemeProvider";
import { FocusableCard } from "./FocusableCard";
import { isValidRoomCode, ROOM_CODE_LENGTH, ROOM_CODE_ALPHABET } from "../lib/syncplayReconcile";
import { FONT_SIZE } from "@evey/theme";

// The room code entry of both ways into a room on a television: the signed-in
// join screen and the guest one reached from the login screen.
//
// The grid below is the alphabet, not a numeric keypad: the code gained letters
// when 5 digits proved enumerable, and a remote cannot paste. Nine columns,
// digits first as they are in the alphabet itself: with six, the pad stood
// taller than the screen, its title cut above and its way back cut below. The
// way back ends the last row for the same reason.
//
// The code is shown as it is typed, one character per box: it is not a
// secret (it was read out or sent to get here), and a viewer who cannot see
// what the remote entered cannot correct it. A refused code stays on screen,
// in the error colour, so the wrong character can be found; the next
// character typed starts a new code.
const KEYS_PER_ROW = 9;
const KEY_WIDTH = 72;
const KEY_GAP = 10;

const KEYPAD_ROWS: string[][] = (() => {
  const keys: string[] = [...ROOM_CODE_ALPHABET, "del"];
  const rows: string[][] = [];
  for (let i = 0; i < keys.length; i += KEYS_PER_ROW) {
    rows.push(keys.slice(i, i + KEYS_PER_ROW));
  }
  return rows;
})();

interface RoomCodePadProps {
  title: string;
  desc: string;
  // Resolves once the screen has moved on; rejects when the code is refused.
  onSubmit: (code: string) => Promise<void>;
  onBack: () => void;
}

export function RoomCodePad({ title, desc, onSubmit, onBack }: RoomCodePadProps) {
  const { t } = useTranslation();
  const theme = useTheme();
  const [code, setCode] = useState("");
  const [joining, setJoining] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The code on screen was refused: it stays to be read, and is replaced, not
  // extended, by the next character.
  const [refused, setRefused] = useState(false);

  const handleSubmit = useCallback(
    async (candidate: string) => {
      if (!isValidRoomCode(candidate) || joining) return;
      setJoining(true);
      setError(null);
      setRefused(false);
      try {
        await onSubmit(candidate);
      } catch {
        setError(t("media.syncplay.joinError", "Could not join - check the code."));
        setRefused(true);
        setJoining(false);
      }
    },
    [joining, onSubmit, t],
  );

  function handleKeyPress(key: string) {
    if (joining) return;
    if (error) setError(null);
    if (key === "del") {
      // Deleting from a refused code corrects it: what is left is kept.
      setRefused(false);
      setCode(code.slice(0, -1));
      return;
    }
    const base = refused ? "" : code;
    setRefused(false);
    if (base.length >= ROOM_CODE_LENGTH) return;
    const next = base + key;
    setCode(next);
    if (next.length === ROOM_CODE_LENGTH) void handleSubmit(next);
  }

  return (
    <View style={[styles.container, { backgroundColor: theme.colors.bg }]}>
      <Text style={[styles.title, { color: theme.colors.text }]}>
        {title}
      </Text>
      <Text style={[styles.desc, { color: theme.colors.textMuted }]}>
        {desc}
      </Text>

      <View
        style={styles.code}
        accessible
        accessibilityLabel={t("media.syncplay.codeInput", "Room code")}
        accessibilityValue={{ text: code }}
        testID="syncplay-code"
      >
        {Array.from({ length: ROOM_CODE_LENGTH }).map((_, i) => (
          <View
            key={i}
            style={[
              styles.codeBox,
              {
                backgroundColor: theme.colors.surface,
                borderColor: refused ? theme.colors.error : i === code.length && !joining ? theme.colors.accent : theme.colors.border,
              },
            ]}
          >
            <Text style={[styles.codeChar, { color: refused ? theme.colors.error : theme.colors.text }]}>{code[i] ?? ""}</Text>
          </View>
        ))}
      </View>

      {joining ? (
        <ActivityIndicator color={theme.colors.accent} size="small" style={styles.status} />
      ) : error ? (
        <Text style={[styles.error, { color: theme.colors.error }]}>{error}</Text>
      ) : (
        <View style={styles.status} />
      )}

      <View style={styles.keypad}>
        {KEYPAD_ROWS.map((row, ri) => (
          <View key={ri} style={styles.keypadRow}>
            {row.map((key, ki) => (
                <FocusableCard
                  key={ki}
                  hasTVPreferredFocus={ri === 0 && ki === 0}
                  onPress={() => handleKeyPress(key)}
                  disabled={joining}
                  accessibilityLabel={key === "del" ? t("common.delete", "Delete") : key}
                  style={[styles.key, { backgroundColor: theme.colors.surface }]}
                >
                  <Text style={[styles.keyText, { color: theme.colors.text }]}>
                    {key === "del" ? "⌫" : key}
                  </Text>
                </FocusableCard>
            ))}
            {ri === KEYPAD_ROWS.length - 1 ? (
              <FocusableCard
                onPress={onBack}
                accessibilityLabel={t("common.back", "Back")}
                style={[styles.backBtn, { width: backWidth(row.length), backgroundColor: theme.colors.surface }]}
              >
                <Text style={[styles.backText, { color: theme.colors.accent }]}>{t("common.back", "Back")}</Text>
              </FocusableCard>
            ) : null}
          </View>
        ))}
      </View>
    </View>
  );
}

// What the keys of the last row leave of it.
function backWidth(keysInRow: number): number {
  const free = Math.max(2, KEYS_PER_ROW - keysInRow);
  return free * KEY_WIDTH + (free - 1) * KEY_GAP;
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
    justifyContent: "center",
    alignItems: "center",
    paddingHorizontal: 24,
    paddingVertical: 8,
  },
  title: {
    fontSize: FONT_SIZE["3xl"],
    fontWeight: "bold",
    marginBottom: 8,
  },
  desc: {
    fontSize: FONT_SIZE.base,
    marginBottom: 12,
  },
  code: {
    flexDirection: "row",
    gap: 12,
    marginBottom: 8,
  },
  codeBox: {
    width: 56,
    height: 60,
    borderRadius: 8,
    borderWidth: 2,
    alignItems: "center",
    justifyContent: "center",
  },
  codeChar: {
    fontSize: FONT_SIZE["3xl"],
    fontWeight: "700",
  },
  status: {
    height: 24,
    marginTop: 4,
    marginBottom: 4,
  },
  error: {
    fontSize: FONT_SIZE.sm,
    textAlign: "center",
    marginTop: 4,
    marginBottom: 4,
  },
  keypad: {
    gap: KEY_GAP,
    marginTop: 8,
  },
  keypadRow: {
    flexDirection: "row",
    gap: KEY_GAP,
  },
  key: {
    width: KEY_WIDTH,
    height: 46,
    borderRadius: 8,
    alignItems: "center",
    justifyContent: "center",
  },
  keyText: {
    fontSize: FONT_SIZE.xl,
    fontWeight: "600",
  },
  backBtn: {
    height: 46,
    borderRadius: 8,
    alignItems: "center",
    justifyContent: "center",
  },
  backText: {
    fontSize: FONT_SIZE.lg,
    fontWeight: "600",
  },
});
