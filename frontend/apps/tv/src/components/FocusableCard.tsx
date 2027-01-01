import React, { useState, useCallback, useEffect, useRef } from "react";
import { rememberFocus } from "../lib/focusMemory";
import { Pressable, StyleSheet, View, findNodeHandle, type LayoutChangeEvent, type ViewStyle, type StyleProp, type AccessibilityState, type ViewInstance } from "react-native";
import { useTheme } from "../providers/ThemeProvider";
import { useLiteMode } from "../lib/liteMode";
import { FOCUS_RING_WIDTH, FOCUS_ZOOM, focusZoomFor } from "../lib/focusRing";
import { useFocusReveal } from "./FocusScroll";

interface FocusableCardProps {
  onPress?: () => void;
  children: React.ReactNode;
  style?: StyleProp<ViewStyle>;
  focusedStyle?: StyleProp<ViewStyle>;
  hasTVPreferredFocus?: boolean;
  accessibilityLabel?: string;
  // accessibilityState conveys selected/disabled to the screen reader - a
  // colour-only "active" chip is invisible without it. Optional, so every
  // existing call site is unchanged.
  accessibilityState?: AccessibilityState;
  // disabled stops the Pressable AND tells the screen reader, so an in-flight
  // action cannot be re-fired by a second click of the remote. Merged into
  // accessibilityState rather than overriding whatever the caller passed.
  disabled?: boolean;
  // Focus passthrough for callers that must react to the remote landing here -
  // e.g. the home hero pausing its auto-rotation while its Play button holds
  // focus, so Play always acts on the title on screen. Optional: existing call
  // sites are unchanged.
  onFocus?: () => void;
  onBlur?: () => void;
  // Bumped by a caller that must put the remote here after mount, where
  // hasTVPreferredFocus no longer applies. 0 or unset never asks.
  focusRequest?: number;
  // The ring's colour, for a card that is itself accent-coloured: an accent
  // ring around it would not show.
  ringColor?: string;
  // The element UP leads to, as a native tag, where the nearest one is not
  // the one meant.
  nextFocusUp?: number;
  // The last card of a row of a grid: RIGHT stays on it, where the platform
  // went to whatever stood further right above the grid.
  rowEnd?: boolean;
  // Not part of the page (the home shortcut): the page's remembered element
  // stays the one the viewer left.
  outsidePage?: boolean;
}

export const FocusableCard = React.memo(function FocusableCard({
  onPress,
  children,
  style,
  focusedStyle,
  hasTVPreferredFocus,
  accessibilityLabel,
  accessibilityState,
  disabled,
  onFocus,
  onBlur,
  focusRequest,
  ringColor,
  nextFocusUp,
  rowEnd,
  outsidePage,
}: FocusableCardProps) {
  const [focused, setFocused] = useState(false);
  // A wide card grows by a share of its width: a row as wide as the screen
  // pushed its ring past both edges. The growth is capped in dp instead.
  const [zoom, setZoom] = useState(FOCUS_ZOOM);
  const handleLayout = useCallback((e: LayoutChangeEvent) => {
    const { width, height } = e.nativeEvent.layout;
    setZoom(focusZoomFor(Math.max(width, height)));
  }, []);
  const pressableRef = useRef<ViewInstance>(null);
  const [ownTag, setOwnTag] = useState<number | undefined>(undefined);
  useEffect(() => {
    setOwnTag(rowEnd ? (findNodeHandle(pressableRef.current) ?? undefined) : undefined);
  }, [rowEnd]);
  useEffect(() => {
    if (!focusRequest) return;
    (pressableRef.current as unknown as { requestTVFocus?: () => void } | null)?.requestTVFocus?.();
  }, [focusRequest]);
  const theme = useTheme();
  // The light mode keeps the accent border and drops the zoom: scaling a card
  // re-rasterises it, poster included, on every focus move.
  const lite = useLiteMode();

  // The screen scrolls until this card shows whole, when it sits in one that does.
  const reveal = useFocusReveal();
  // The caller hears of the focus first: a screen that places part of itself
  // by its own rule decides there whether this card is one it leaves alone.
  const handleFocus = useCallback(() => {
    setFocused(true);
    if (!outsidePage) rememberFocus(pressableRef.current);
    onFocus?.();
    reveal(pressableRef.current);
  }, [onFocus, reveal, outsidePage]);
  // The card a screen starts on claims the focus once: still claiming it
  // after the viewer had moved on, it took the focus back, and the screen back
  // to its top, each time the screen returned from the one opened over it.
  const [claimSpent, setClaimSpent] = useState(false);
  useEffect(() => {
    if (hasTVPreferredFocus) setClaimSpent(false);
  }, [hasTVPreferredFocus]);
  const handleBlur = useCallback(() => {
    setFocused(false);
    if (hasTVPreferredFocus) setClaimSpent(true);
    onBlur?.();
  }, [onBlur, hasTVPreferredFocus]);

  return (
    <Pressable
      ref={pressableRef}
      onPress={onPress}
      onFocus={handleFocus}
      onBlur={handleBlur}
      onLayout={handleLayout}
      disabled={disabled}
      nextFocusUp={nextFocusUp}
      nextFocusRight={ownTag}
      hasTVPreferredFocus={hasTVPreferredFocus && !claimSpent}
      style={[
        styles.card,
        style,
        outerSize(style),
        focused && !lite && (zoom === FOCUS_ZOOM ? styles.focused : { transform: [{ scale: zoom }] }),
        focused && focusedStyle,
      ]}
      accessible={true}
      accessibilityLabel={accessibilityLabel}
      accessibilityRole="button"
      accessibilityState={disabled ? { ...accessibilityState, disabled: true } : accessibilityState}
    >
      {children}
      {/* Drawn OVER the children, not as the card's own border: a poster as
          wide as the card covered the border's left and right edges. Offset by
          the border width so it hugs the outer edge, with the card's radius. */}
      {focused && (
        <View
          pointerEvents="none"
          style={[styles.ring, { borderColor: ringColor ?? ringColorFor(style, theme.colors.accent, theme.colors.text), borderRadius: ringRadius(style) }]}
        />
      )}
    </Pressable>
  );
});

const BORDER_WIDTH = FOCUS_RING_WIDTH;
const DEFAULT_RADIUS = 8;

// Own flattening: the screens' tests mock react-native down to a few parts.
function flatten(style: StyleProp<ViewStyle>): ViewStyle {
  if (Array.isArray(style)) return Object.assign({}, ...(style as unknown[]).map((s) => flatten(s as StyleProp<ViewStyle>)));
  return style && typeof style === "object" ? (style as ViewStyle) : {};
}

// An accent ring around a card filled with the accent does not show: the
// main button of a dialog looked the same with and without the focus.
function ringColorFor(style: StyleProp<ViewStyle>, accent: string, onDark: string): string {
  return flatten(style).backgroundColor === accent ? onDark : accent;
}

function ringRadius(style: StyleProp<ViewStyle>): number {
  const r = flatten(style).borderRadius;
  return typeof r === "number" ? r : DEFAULT_RADIUS;
}

// A numeric size in the caller's style is the size of its content (a poster
// as wide as the card): the border is added outside it, or the content sat
// inside the left edge and past the right one.
function outerSize(style: StyleProp<ViewStyle>): ViewStyle | null {
  const flat = flatten(style);
  const out: { width?: number; height?: number } = {};
  if (typeof flat.width === "number") out.width = flat.width + 2 * BORDER_WIDTH;
  if (typeof flat.height === "number") out.height = flat.height + 2 * BORDER_WIDTH;
  return out.width !== undefined || out.height !== undefined ? out : null;
}

const styles = StyleSheet.create({
  // The transparent border keeps the card's size whether or not it is
  // focused; the visible ring is the overlay below.
  card: {
    borderWidth: BORDER_WIDTH,
    borderColor: "transparent",
    borderRadius: DEFAULT_RADIUS,
  },
  ring: {
    position: "absolute",
    top: -BORDER_WIDTH,
    left: -BORDER_WIDTH,
    right: -BORDER_WIDTH,
    bottom: -BORDER_WIDTH,
    borderWidth: BORDER_WIDTH,
  },
  focused: {
    transform: [{ scale: FOCUS_ZOOM }],
  },
});
