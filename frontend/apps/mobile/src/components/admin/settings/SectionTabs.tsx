import { useEffect, useRef, useState } from "react";
import { Pressable, ScrollView, StyleSheet, Text, View, type ScrollViewInstance } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { FONT_SIZE } from "@evey/theme";
import { useTheme } from "../../../providers/ThemeProvider";

export interface SectionTab {
  id: string;
  label: string;
}

interface SectionTabsProps {
  /** Accessible name of the tab list. */
  label: string;
  tabs: SectionTab[];
  value: string;
  onChange: (id: string) => void;
  testID?: string;
}

// SectionTabs is the section menu of a long settings screen on a phone: one
// horizontally scrolling row of tabs. Eight section names do not fit 390 px,
// so the row scrolls, and it scrolls by itself to keep the open tab in view
// (with a peek of its neighbour, so the row reads as scrollable). An arrow
// stands at the right end while tabs remain there: a row cut exactly between
// two tabs would look complete.
export function SectionTabs({ label, tabs, value, onChange, testID }: SectionTabsProps) {
  const theme = useTheme();
  const scroller = useRef<ScrollViewInstance>(null);
  const spans = useRef<Record<string, { x: number; width: number }>>({});

  const [row, setRow] = useState({ view: 0, content: 0, x: 0 });
  const more = row.view > 0 && row.content - row.view - row.x > 8;

  useEffect(() => {
    const span = spans.current[value];
    if (span) scroller.current?.scrollTo?.({ x: Math.max(0, span.x - 48), animated: true });
  }, [value]);

  return (
    <View style={[styles.bar, { backgroundColor: theme.colors.bg, borderBottomColor: theme.colors.border }]}>
      <ScrollView
        ref={scroller}
        horizontal
        showsHorizontalScrollIndicator={false}
        onLayout={(e) => { const { width } = e.nativeEvent.layout; setRow((r) => ({ ...r, view: width })); }}
        onContentSizeChange={(width) => setRow((r) => ({ ...r, content: width }))}
        onScroll={(e) => { const { x } = e.nativeEvent.contentOffset; setRow((r) => ({ ...r, x })); }}
        scrollEventThrottle={100}
        contentContainerStyle={styles.row}
        accessibilityRole="tablist"
        accessibilityLabel={label}
        testID={testID}
      >
        {tabs.map((tab) => {
          const active = tab.id === value;
          return (
            <Pressable
              key={tab.id}
              onPress={() => onChange(tab.id)}
              onLayout={(e) => {
                spans.current[tab.id] = { x: e.nativeEvent.layout.x, width: e.nativeEvent.layout.width };
              }}
              accessibilityRole="tab"
              accessibilityLabel={tab.label}
              accessibilityState={{ selected: active }}
              testID={`section-tab-${tab.id}`}
              style={[
                styles.tab,
                {
                  borderRadius: theme.radii.md,
                  backgroundColor: active ? theme.colors.accent : theme.colors.surface,
                  borderColor: active ? theme.colors.accent : theme.colors.border,
                },
              ]}
            >
              <Text style={{ color: active ? theme.colors.onAccent : theme.colors.text, fontSize: FONT_SIZE.xs, fontWeight: "600" }}>
                {tab.label}
              </Text>
            </Pressable>
          );
        })}
      </ScrollView>
      {more && (
        <Pressable
          onPress={() => scroller.current?.scrollTo?.({ x: row.x + row.view * 0.7, animated: true })}
          accessible={false}
          importantForAccessibility="no"
          testID="section-tabs-more"
          style={[styles.more, { backgroundColor: theme.colors.bg, borderLeftColor: theme.colors.border }]}
        >
          <Ionicons name="chevron-forward" size={18} color={theme.colors.textMuted} />
        </Pressable>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  bar: { borderBottomWidth: StyleSheet.hairlineWidth },
  more: { position: "absolute", top: 0, bottom: 0, right: 0, width: 32, alignItems: "center", justifyContent: "center", borderLeftWidth: StyleSheet.hairlineWidth },
  row: { paddingHorizontal: 16, paddingVertical: 10, gap: 8 },
  tab: { borderWidth: 1, paddingHorizontal: 14, minHeight: 40, justifyContent: "center" },
});
