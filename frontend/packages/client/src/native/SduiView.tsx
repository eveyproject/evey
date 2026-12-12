import { Fragment, type ReactElement, type ReactNode } from "react";
import { StyleSheet, Text, View } from "react-native";
import type { SduiAction, SduiDocument, SduiNode, SduiTone } from "../sdui/schema";

// The React Native renderer of a sanitized SduiDocument, shared by the phone
// and the television. It draws with plain View and Text: nothing a plugin
// sends is ever markup, a style or a component name.
//
// What differs between the two apps is what holds a press. Each gives its
// own through renderPressable: a Pressable on the phone, the television's
// focusable card, so the D-pad lands on every link, navigable row and button
// and on nothing else. A document with nothing to press takes no focus.
//
// The "grid" layout is a hint for wide screens; here every document stacks.

export interface SduiColors {
  text: string;
  textMuted: string;
  accent: string;
  success: string;
  warning: string;
  surface: string;
  surfaceRaised: string;
  border: string;
}

export interface SduiFontSizes {
  /** Panel titles, text, links, buttons. */
  body: number;
  /** Table cells, key-value rows, stat labels. */
  small: number;
}

export interface SduiPressableProps {
  /** What the control is, for the app's own styling and tests. */
  kind: "link" | "row" | "button";
  /** The control's accessible name. */
  label: string;
  disabled: boolean;
  onPress: () => void;
  children: ReactNode;
}

export interface SduiViewProps {
  doc: SduiDocument;
  colors: SduiColors;
  fontSizes: SduiFontSizes;
  /** An action is on its way: buttons are held. */
  busy: boolean;
  /** Follows an internal app route; the sanitizer already vetted it. */
  onNavigate: (to: string) => void;
  /** Runs a button's action; null is an action this client does not understand. */
  onAction: (action: SduiAction | null) => void;
  /** The app's pressable: what takes the touch on a phone, the focus on a television. */
  renderPressable: (props: SduiPressableProps) => ReactElement;
}

type Ctx = Omit<SduiViewProps, "doc">;

function toneColor(tone: SduiTone, colors: SduiColors): string {
  switch (tone) {
    case "accent":
      return colors.accent;
    case "ok":
      return colors.success;
    case "warn":
      return colors.warning;
    case "muted":
      return colors.textMuted;
    default:
      return colors.text;
  }
}

function NodeView({ node, ctx }: { node: SduiNode; ctx: Ctx }) {
  const { colors, fontSizes } = ctx;
  switch (node.type) {
    case "panel":
      return (
        <View testID="sdui-panel" style={[styles.panel, { backgroundColor: colors.surface, borderColor: colors.border }]}>
          {(node.title !== "" || node.subtitle !== "") && (
            <View style={[styles.panelHeader, { borderBottomColor: colors.border }]}>
              <Text accessibilityRole="header" style={{ color: colors.text, fontSize: fontSizes.body, fontWeight: "600" }}>
                {node.title}
              </Text>
              {node.subtitle !== "" && <Text style={{ color: colors.textMuted, fontSize: fontSizes.small }}>{node.subtitle}</Text>}
            </View>
          )}
          {node.children.map((c, i) => (
            <NodeView key={i} node={c} ctx={ctx} />
          ))}
        </View>
      );
    case "statBar":
      return (
        <View testID="sdui-statBar" style={styles.block}>
          {node.items.map((s, i) => {
            const pct = Math.max(0, Math.min(100, (s.value / s.max) * 100));
            return (
              <View key={i} style={styles.statRow}>
                <Text numberOfLines={1} style={[styles.statLabel, { color: colors.textMuted, fontSize: fontSizes.small }]}>
                  {s.label}
                </Text>
                <View
                  accessibilityRole="progressbar"
                  accessibilityLabel={s.label}
                  accessibilityValue={{ min: 0, max: s.max, now: Math.max(0, Math.min(s.max, s.value)) }}
                  style={[styles.statTrack, { backgroundColor: colors.surfaceRaised }]}
                >
                  <View style={[styles.statFill, { backgroundColor: colors.accent, width: `${pct}%` }]} />
                </View>
                <Text numberOfLines={1} style={[styles.statValue, { color: colors.text, fontSize: fontSizes.small }]}>
                  {String(s.value)}
                </Text>
              </View>
            );
          })}
        </View>
      );
    case "table":
      return (
        <View testID="sdui-table">
          {node.columns.length > 0 && (
            <View style={[styles.row, { borderBottomColor: colors.border }]}>
              {node.columns.map((c, i) => (
                <Text key={i} numberOfLines={1} style={[i === 0 ? styles.cellMain : styles.cellSide, { color: colors.textMuted, fontSize: fontSizes.small }]}>
                  {c}
                </Text>
              ))}
            </View>
          )}
          {node.rows.map((r, i) => {
            const cells = (
              <View style={[styles.row, { borderBottomColor: colors.border }]}>
                {r.cells.map((cell, j) => (
                  <Text
                    key={j}
                    numberOfLines={1}
                    style={[j === 0 ? styles.cellMain : styles.cellSide, { color: j === 0 ? toneColor(r.tone, colors) : colors.textMuted, fontSize: fontSizes.small }]}
                  >
                    {cell}
                  </Text>
                ))}
              </View>
            );
            if (r.to === "") return <Fragment key={i}>{cells}</Fragment>;
            const to = r.to;
            return (
              <Fragment key={i}>
                {ctx.renderPressable({ kind: "row", label: r.cells.filter((c) => c !== "").join(", "), disabled: false, onPress: () => ctx.onNavigate(to), children: cells })}
              </Fragment>
            );
          })}
        </View>
      );
    case "kv":
      return (
        <View testID="sdui-kv">
          {node.pairs.map((p, i) => (
            <View key={i} style={[styles.row, { borderBottomColor: colors.border }]}>
              <Text numberOfLines={1} style={[styles.cellMain, { color: colors.textMuted, fontSize: fontSizes.small }]}>
                {p.k}
              </Text>
              <Text numberOfLines={1} style={[styles.kvValue, { color: toneColor(p.tone, colors), fontSize: fontSizes.small }]}>
                {p.v}
              </Text>
            </View>
          ))}
        </View>
      );
    case "text":
      return (
        <Text testID="sdui-text" style={[styles.text, { color: toneColor(node.tone, colors), fontSize: fontSizes.body }]}>
          {node.value}
        </Text>
      );
    case "link": {
      const label = (
        <View style={styles.link}>
          <Text numberOfLines={1} style={[styles.cellMain, { color: toneColor(node.tone, colors), fontSize: fontSizes.body }]}>
            {node.label}
          </Text>
          {node.to !== "" && <Text style={{ color: colors.textMuted, fontSize: fontSizes.body }}>›</Text>}
        </View>
      );
      if (node.to === "") return <View testID="sdui-link">{label}</View>;
      const to = node.to;
      return <View testID="sdui-link">{ctx.renderPressable({ kind: "link", label: node.label, disabled: false, onPress: () => ctx.onNavigate(to), children: label })}</View>;
    }
    case "button": {
      const action = node.action;
      const disabled = action === null || ctx.busy;
      const face = (
        <View style={[styles.button, { backgroundColor: colors.surfaceRaised, borderColor: colors.border, opacity: disabled ? 0.5 : 1 }]}>
          <Text numberOfLines={1} style={{ color: toneColor(node.tone, colors), fontSize: fontSizes.body }}>
            {node.label}
          </Text>
        </View>
      );
      return (
        <View testID="sdui-button" style={styles.buttonSlot}>
          {ctx.renderPressable({ kind: "button", label: node.label, disabled, onPress: () => ctx.onAction(action), children: face })}
        </View>
      );
    }
  }
}

export function SduiView({ doc, ...ctx }: SduiViewProps) {
  return (
    <View testID="sdui-root" style={styles.root}>
      {doc.nodes.map((n, i) => (
        <NodeView key={i} node={n} ctx={ctx} />
      ))}
    </View>
  );
}

const styles = StyleSheet.create({
  root: { gap: 12 },
  panel: { borderWidth: 1, borderRadius: 12, overflow: "hidden" },
  panelHeader: { paddingHorizontal: 12, paddingVertical: 10, borderBottomWidth: 1, gap: 2 },
  block: { paddingHorizontal: 12, paddingVertical: 8, gap: 8 },
  statRow: { flexDirection: "row", alignItems: "center", gap: 8 },
  statLabel: { width: 96 },
  statTrack: { flex: 1, height: 6, borderRadius: 3, overflow: "hidden" },
  statFill: { height: 6 },
  statValue: { width: 56, textAlign: "right" },
  row: { flexDirection: "row", alignItems: "center", gap: 12, paddingHorizontal: 12, paddingVertical: 8, borderBottomWidth: StyleSheet.hairlineWidth },
  cellMain: { flex: 1 },
  cellSide: { width: 80, textAlign: "right" },
  kvValue: { flexShrink: 1, textAlign: "right" },
  text: { paddingHorizontal: 12, paddingVertical: 8 },
  link: { flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 12, paddingVertical: 10 },
  buttonSlot: { paddingHorizontal: 12, paddingVertical: 8, alignItems: "flex-start" },
  button: { borderWidth: 1, borderRadius: 8, paddingHorizontal: 16, paddingVertical: 10 },
});
