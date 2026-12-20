import { Fragment, useEffect, useState, type ReactElement, type ReactNode } from "react";
import { Image, Platform, StyleSheet, Text, TextInput, View, type StyleProp, type ViewStyle } from "react-native";
import { groupLayers, type SduiAction, type SduiAnchor, type SduiDocument, type SduiNode, type SduiRatio, type SduiTextSize, type SduiTone } from "../sdui/schema";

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
//
// A picture is a file of the plugin on the Evey server. The app says where
// (resolveAsset: the server's address and the viewer's token) and plays a
// video with its own player (renderVideo), so this file needs no media
// library and the television can free the decoder when a film starts.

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

/** Where a picture is fetched from: an address on the Evey server, with the headers that authorize it. */
export interface SduiAsset {
  uri: string;
  headers?: Record<string, string>;
}

export interface SduiVideoProps {
  source: SduiAsset;
  /** Shown until the video plays, and in its place while it may not. */
  poster: SduiAsset | null;
  /** What the picture shows, for a screen reader. */
  alt: string;
  style: StyleProp<ViewStyle>;
}

export interface SduiPressableProps {
  /** What the control is, for the app's own styling and tests. */
  kind: "link" | "row" | "button" | "option";
  /** An option only: the one that is chosen. */
  selected?: boolean;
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
  /** Runs an action; null is one this client does not understand. `values` is what the viewer typed, by input name. */
  onAction: (action: SduiAction | null, values?: Record<string, string>) => void;
  /** Where a picture of the plugin is fetched from. */
  resolveAsset: (src: string, rev: string) => SduiAsset;
  /** The app's player for a muted, looping background video. */
  renderVideo: (props: SduiVideoProps) => ReactElement;
  /** The app's pressable: what takes the touch on a phone, the focus on a television. */
  renderPressable: (props: SduiPressableProps) => ReactElement;
  /**
   * The screen is wide enough for a `grid` document's nodes to sit side by
   * side (a television). Off, a grid is stacked like any other document.
   */
  wide?: boolean;
  /**
   * The height the slot gives a plugin, as it gives a web module (the home
   * section's band): a layers frame takes it, whatever its ratio.
   */
  frameHeight?: number;
}

type Ctx = Omit<SduiViewProps, "doc" | "wide">;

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

const TEXT_SCALE: Record<SduiTextSize, number> = { sm: 0.85, md: 1, lg: 1.5, xl: 2.6 };
const IMAGE_SIDE = { sm: 3, md: 6, lg: 10 } as const; // in body font sizes
const RATIO: Record<SduiRatio, number> = { "16:9": 16 / 9, "21:9": 21 / 9, "32:9": 32 / 9, "4:3": 4 / 3, "3:1": 3, "1:1": 1 };

// Where an anchor puts a layer in the frame: the vertical then the
// horizontal placement of a column that fills it.
const ANCHOR: Record<Exclude<SduiAnchor, "fill">, { justifyContent: "flex-start" | "center" | "flex-end"; alignItems: "flex-start" | "center" | "flex-end" }> = {
  "top-start": { justifyContent: "flex-start", alignItems: "flex-start" },
  top: { justifyContent: "flex-start", alignItems: "center" },
  "top-end": { justifyContent: "flex-start", alignItems: "flex-end" },
  start: { justifyContent: "center", alignItems: "flex-start" },
  center: { justifyContent: "center", alignItems: "center" },
  end: { justifyContent: "center", alignItems: "flex-end" },
  "bottom-start": { justifyContent: "flex-end", alignItems: "flex-start" },
  bottom: { justifyContent: "flex-end", alignItems: "center" },
  "bottom-end": { justifyContent: "flex-end", alignItems: "flex-end" },
};

// A text field whose value leaves with its action. The value is the
// viewer's until the document changes the one it carries.
function InputView({ node, ctx }: { node: Extract<SduiNode, { type: "input" }>; ctx: Ctx }) {
  const { colors, fontSizes } = ctx;
  const [value, setValue] = useState(node.value);
  const [focused, setFocused] = useState(false);
  useEffect(() => setValue(node.value), [node.value]);
  const disabled = node.action === null || ctx.busy;
  const submit = () => {
    if (!disabled) ctx.onAction(node.action, { [node.name]: value });
  };
  const label = node.submit !== "" ? node.submit : node.label;
  return (
    <View testID="sdui-input" style={styles.block}>
      {node.label !== "" && <Text style={{ color: colors.textMuted, fontSize: fontSizes.small }}>{node.label}</Text>}
      <TextInput
        testID="sdui-input-field"
        accessibilityLabel={node.label !== "" ? node.label : node.placeholder}
        value={value}
        onChangeText={setValue}
        onSubmitEditing={submit}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        editable={!disabled}
        placeholder={node.placeholder}
        placeholderTextColor={colors.textMuted}
        maxLength={100}
        autoCorrect={false}
        returnKeyType="search"
        style={[styles.input, { color: colors.text, fontSize: fontSizes.body, backgroundColor: colors.surfaceRaised, borderColor: focused ? colors.accent : colors.border, opacity: disabled ? 0.5 : 1 }]}
      />
      {label !== "" && (
        <View style={styles.inputSubmit}>
          {ctx.renderPressable({
            kind: "button",
            label,
            disabled,
            onPress: submit,
            children: (
              <View style={[styles.button, { backgroundColor: colors.surfaceRaised, borderColor: colors.border, opacity: disabled ? 0.5 : 1 }]}>
                <Text numberOfLines={1} style={{ color: colors.accent, fontSize: fontSizes.body }}>{label}</Text>
              </View>
            ),
          })}
        </View>
      )}
    </View>
  );
}

// fill: the node covers its layer (a background). onPicture: it is read
// over a picture, so its text is light and shadowed whatever the theme.
function NodeView({ node, ctx, fill = false, onPicture = false }: { node: SduiNode; ctx: Ctx; fill?: boolean; onPicture?: boolean }) {
  const { colors, fontSizes } = ctx;
  switch (node.type) {
    case "image": {
      const side = node.size === "sm" || node.size === "md" || node.size === "lg" ? IMAGE_SIDE[node.size] * fontSizes.body : 0;
      const box = fill || node.size === "fill" ? (fill ? StyleSheet.absoluteFill : styles.imageWide) : side > 0 ? { width: side, height: side } : styles.imageAuto;
      return (
        <Image
          testID="sdui-image"
          accessibilityLabel={node.alt}
          accessible={node.alt !== ""}
          source={ctx.resolveAsset(node.src, node.rev)}
          resizeMode={node.fit}
          style={[box, !fill && !onPicture && styles.imageInset]}
        />
      );
    }
    case "video":
      return (
        <View testID="sdui-video" style={fill ? StyleSheet.absoluteFill : styles.videoBox}>
          {ctx.renderVideo({
            source: ctx.resolveAsset(node.src, node.rev),
            poster: node.poster !== "" ? ctx.resolveAsset(node.poster, node.rev) : null,
            alt: node.alt,
            style: StyleSheet.absoluteFill,
          })}
        </View>
      );
    case "overlay":
      // A loop in "screen" over the layers under it: its black vanishes, its
      // light adds to the picture (rain or snow over a sky). The app's own
      // player plays it, so it frees its decoder with the other loops; never
      // with a poster, a still frame of rain would hang there. Only over a
      // picture: anywhere else there is nothing to light up. Android blends a
      // view with what lies under it from Android 10 on; before, the loop's
      // black would cover the picture whole, so the picture shows alone.
      if (!onPicture || !blendsViews()) return null;
      return (
        <View testID="sdui-overlay" pointerEvents="none" style={[StyleSheet.absoluteFill, styles.overlay]}>
          {ctx.renderVideo({ source: ctx.resolveAsset(node.src, node.rev), poster: null, alt: "", style: StyleSheet.absoluteFill })}
        </View>
      );
    case "layers":
      return (
        <View testID="sdui-layers" style={[styles.layers, ctx.frameHeight !== undefined ? { height: ctx.frameHeight } : { aspectRatio: RATIO[node.ratio] }, { backgroundColor: colors.surfaceRaised }]}>
          {groupLayers(node.layers).map((g, i) =>
            g.anchor === "fill" ? (
              <View key={i} style={StyleSheet.absoluteFill}>
                <NodeView node={g.children[0]} ctx={ctx} fill onPicture />
              </View>
            ) : (
              <View key={i} pointerEvents="box-none" style={[StyleSheet.absoluteFill, styles.layer, ANCHOR[g.anchor]]}>
                {g.children.map((c, j) => <NodeView key={j} node={c} ctx={ctx} onPicture />)}
              </View>
            ),
          )}
        </View>
      );
    case "input":
      return <InputView node={node} ctx={ctx} />;
    case "options":
      return (
        <View testID="sdui-options" accessibilityRole="radiogroup" accessibilityLabel={node.label}>
          {node.label !== "" && <Text style={[styles.text, { color: colors.textMuted, fontSize: fontSizes.small }]}>{node.label}</Text>}
          {node.items.map((it, i) => {
            const action = it.action;
            const disabled = action === null || ctx.busy;
            const face = (
              <View style={[styles.row, { borderBottomColor: colors.border, opacity: disabled ? 0.5 : 1 }]}>
                <View style={styles.cellMain}>
                  <Text numberOfLines={1} style={{ color: it.selected ? colors.accent : colors.text, fontSize: fontSizes.body }}>{it.label}</Text>
                  {it.detail !== "" && <Text numberOfLines={1} style={{ color: colors.textMuted, fontSize: fontSizes.small }}>{it.detail}</Text>}
                </View>
                {it.selected && <Text style={{ color: colors.accent, fontSize: fontSizes.body }}>✓</Text>}
              </View>
            );
            return (
              <Fragment key={i}>
                {ctx.renderPressable({ kind: "option", selected: it.selected, label: it.detail !== "" ? `${it.label}, ${it.detail}` : it.label, disabled, onPress: () => ctx.onAction(action), children: face })}
              </Fragment>
            );
          })}
        </View>
      );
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
        <Text
          testID="sdui-text"
          style={[
            styles.text,
            { color: onPicture && node.tone === "default" ? PICTURE_TEXT : toneColor(node.tone, colors), fontSize: fontSizes.body * TEXT_SCALE[node.size] },
            node.size === "xl" && styles.textDisplay,
            node.weight === "bold" && styles.textBold,
            onPicture && styles.textOnPicture,
          ]}
        >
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

export function SduiView({ doc, wide = false, ...ctx }: SduiViewProps) {
  if (!wide || doc.layout !== "grid") {
    return (
      <View testID="sdui-root" style={styles.root}>
        {doc.nodes.map((n, i) => (
          <NodeView key={i} node={n} ctx={ctx} />
        ))}
      </View>
    );
  }
  // Side by side, except a layers frame: it is as wide as its surface, so it
  // takes a row of its own and the nodes around it share the other rows.
  const rows: { frame: boolean; nodes: { node: SduiNode; i: number }[] }[] = [];
  doc.nodes.forEach((node, i) => {
    const frame = node.type === "layers";
    const last = rows[rows.length - 1];
    if (!frame && last && !last.frame && last.nodes.length < GRID_COLUMNS) last.nodes.push({ node, i });
    else rows.push({ frame, nodes: [{ node, i }] });
  });
  return (
    <View testID="sdui-root" style={styles.root}>
      {rows.map((row) =>
        row.frame ? (
          <NodeView key={row.nodes[0].i} node={row.nodes[0].node} ctx={ctx} />
        ) : (
          <View key={row.nodes[0].i} testID="sdui-row" style={styles.gridRow}>
            {row.nodes.map(({ node, i }) => (
              <View key={i} style={styles.cell}>
                <NodeView node={node} ctx={ctx} />
              </View>
            ))}
          </View>
        ),
      )}
    </View>
  );
}

// Columns of a grid on a wide screen: past it a new row starts.
const GRID_COLUMNS = 3;

// Text read over a picture: light on any theme, the shadow carries it over
// a bright sky.
const PICTURE_TEXT = "#ffffff";

// Whether this system draws a view's mixBlendMode: Android only from API 29.
function blendsViews(): boolean {
  return Platform.OS !== "android" || Number(Platform.Version) >= 29;
}

const styles = StyleSheet.create({
  imageAuto: { alignSelf: "stretch", height: 160 },
  imageWide: { alignSelf: "stretch", aspectRatio: 16 / 9 },
  imageInset: { marginHorizontal: 12, marginVertical: 8 },
  videoBox: { alignSelf: "stretch", aspectRatio: 16 / 9, overflow: "hidden" },
  // isolate: an overlay's blend reaches the layers under it, not the screen.
  layers: { alignSelf: "stretch", borderRadius: 12, overflow: "hidden", isolation: "isolate" },
  layer: { padding: 12 },
  textDisplay: { fontWeight: "300" },
  textBold: { fontWeight: "600" },
  overlay: { mixBlendMode: "screen" },
  textOnPicture: { paddingHorizontal: 0, paddingVertical: 0, textShadowColor: "rgba(0,0,0,0.75)", textShadowOffset: { width: 0, height: 1 }, textShadowRadius: 6 },
  input: { borderWidth: 2, borderRadius: 8, paddingHorizontal: 12, paddingVertical: 10 },
  inputSubmit: { alignItems: "flex-start" },
  root: { gap: 12 },
  gridRow: { flexDirection: "row", alignItems: "flex-start", gap: 12 },
  cell: { flex: 1, minWidth: 0 },
  panel: { borderWidth: 1, borderRadius: 12, overflow: "hidden" },
  panelHeader: { paddingHorizontal: 12, paddingVertical: 10, borderBottomWidth: 1, gap: 2 },
  block: { paddingHorizontal: 12, paddingVertical: 8, gap: 8 },
  statRow: { flexDirection: "row", alignItems: "center", gap: 8 },
  statLabel: { width: 96 },
  statTrack: { flex: 1, height: 6, borderRadius: 3, overflow: "hidden" },
  statFill: { height: 6 },
  statValue: { width: 56, textAlign: "right" },
  row: { flexDirection: "row", alignItems: "center", gap: 12, paddingHorizontal: 12, paddingVertical: 8, borderBottomWidth: StyleSheet.hairlineWidth },
  // In a narrow panel every column gives way a little: the first one is
  // never squeezed to nothing by the others.
  cellMain: { flex: 1, minWidth: 64 },
  cellSide: { flexBasis: 80, flexShrink: 1, minWidth: 44, textAlign: "right" },
  kvValue: { flexShrink: 1, textAlign: "right" },
  text: { paddingHorizontal: 12, paddingVertical: 8 },
  link: { flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 12, paddingVertical: 10 },
  buttonSlot: { paddingHorizontal: 12, paddingVertical: 8, alignItems: "flex-start" },
  button: { borderWidth: 1, borderRadius: 8, paddingHorizontal: 16, paddingVertical: 10 },
});
