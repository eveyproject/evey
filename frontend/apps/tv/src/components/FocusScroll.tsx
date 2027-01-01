import React, { createContext, forwardRef, useCallback, useContext, useImperativeHandle, useMemo, useRef } from "react";
import {
  FlatList,
  Pressable,
  ScrollView,
  TextInput,
  TVFocusGuideView,
  View,
  type FlatListProps,
  type LayoutChangeEvent,
  type NativeScrollEvent,
  type NativeSyntheticEvent,
  type PressableProps,
  type ViewInstance,
  type ScrollViewInstance,
  type ScrollViewProps,
  type TextInputInstance,
  type TextInputProps,
  type ViewProps,
} from "react-native";
import { FOCUS_REVEAL_MARGIN, focusRevealOffset } from "../lib/focusReveal";
import { rememberFocus } from "../lib/focusMemory";

// A screen that scrolls up and down keeps the focused element whole on screen,
// with room around it: the element tells the nearest of these scrollers it
// took the focus, and the scroller moves if the element is cut or flush with
// an edge. A sideways row does the same along its own axis, then hands the
// element to the scroller around the row.

/** What a focused element hands over: itself, as the host view that can be measured. */
type Measurable = {
  measureLayout?: (
    relativeTo: unknown,
    onSuccess: (x: number, y: number, width: number, height: number) => void,
    onFail?: () => void,
  ) => void;
};

type Reveal = (target: unknown) => void;

const FocusRevealContext = createContext<Reveal | null>(null);

/** For a focusable element: call it with the element (a ref's current, or the focus event's currentTarget). */
export function useFocusReveal(): Reveal {
  const reveal = useContext(FocusRevealContext);
  return useCallback((target: unknown) => reveal?.(target), [reveal]);
}

/** A Pressable that asks the scroller around it to show it whole when it takes the focus. */
export const RevealPressable = forwardRef<ViewInstance, PressableProps>(function RevealPressable({ onFocus, ...rest }, ref) {
  const reveal = useFocusReveal();
  return (
    <Pressable
      {...rest}
      ref={ref}
      onFocus={(e) => {
        const target = e.currentTarget;
        rememberFocus(target);
        onFocus?.(e);
        reveal(target);
      }}
    />
  );
});

/** Around a sideways row: RIGHT from its last card stays there, where the platform went to a longer row above or below. */
export function RowEnd({ children, style }: { children: React.ReactNode; style?: ViewProps["style"] }) {
  return (
    <TVFocusGuideView trapFocusRight style={style}>
      {children}
    </TVFocusGuideView>
  );
}

/** A text field that asks the scroller around it to show it whole when it takes the focus. */
export const RevealTextInput = forwardRef<TextInputInstance, TextInputProps>(function RevealTextInput({ onFocus, ...rest }, ref) {
  const reveal = useFocusReveal();
  return (
    <TextInput
      {...rest}
      ref={ref}
      onFocus={(e) => {
        const target = e.currentTarget;
        onFocus?.(e);
        reveal(target);
      }}
    />
  );
});

/** A block whose focusable elements show it whole, not themselves alone: a row and its one button. */
export function FocusRevealGroup({ children, ...rest }: ViewProps) {
  const parent = useContext(FocusRevealContext);
  const ref = useRef<ViewInstance>(null);
  const reveal = useCallback<Reveal>(() => parent?.(ref.current), [parent]);
  return (
    <FocusRevealContext.Provider value={parent ? reveal : null}>
      <View {...rest} ref={ref} collapsable={false}>
        {children}
      </View>
    </FocusRevealContext.Provider>
  );
}

/** For what is drawn over the page (a dialog): its elements do not scroll the page behind it. */
export function FocusRevealBoundary({ children }: { children: React.ReactNode }) {
  return <FocusRevealContext.Provider value={null}>{children}</FocusRevealContext.Provider>;
}

interface Scroller {
  /** The view the content is laid in: elements are measured against it. */
  contentNode: () => unknown;
  scrollTo: (offset: number) => void;
}

function useRevealController(scroller: Scroller, margin: number, enabled?: () => boolean, sideways = false) {
  // A sideways row moves along its own axis, the page around it along the other.
  const around = useContext(FocusRevealContext);
  const aroundRef = useRef(around);
  aroundRef.current = sideways ? around : null;
  const state = useRef({ offset: 0, viewport: 0, content: 0 });
  const scrollerRef = useRef(scroller);
  scrollerRef.current = scroller;
  const enabledRef = useRef(enabled);
  enabledRef.current = enabled;
  const reveal = useCallback<Reveal>(
    (target) => {
      aroundRef.current?.(target);
      const node = target as Measurable | null;
      const content = scrollerRef.current.contentNode();
      if (!node?.measureLayout || !content) return;
      node.measureLayout(
        content,
        (x, y, width, height) => {
          if (enabledRef.current && !enabledRef.current()) return;
          const next = focusRevealOffset({
            itemStart: sideways ? x : y,
            itemSize: sideways ? width : height,
            offset: state.current.offset,
            viewportSize: state.current.viewport,
            contentSize: state.current.content,
            margin,
          });
          if (next === null) return;
          // Its own next press reads from where this one is going.
          state.current.offset = next;
          scrollerRef.current.scrollTo(next);
        },
        () => undefined,
      );
    },
    [margin, sideways],
  );
  const track = useMemo(
    () => ({
      scroll: (e: NativeSyntheticEvent<NativeScrollEvent>) => {
        const at = e.nativeEvent.contentOffset;
        state.current.offset = sideways ? at.x : at.y;
      },
      layout: (e: LayoutChangeEvent) => {
        const { width, height } = e.nativeEvent.layout;
        state.current.viewport = sideways ? width : height;
      },
      contentSize: (w: number, h: number) => {
        state.current.content = sideways ? w : h;
      },
    }),
    [sideways],
  );
  return { reveal, track };
}

interface TVScrollOwnProps {
  /**
   * The remote only moves the focus, and the focus moves the screen. For a
   * page whose first element stands under a tall block with nothing to focus:
   * the scroller took the focus for itself there, with nothing lit.
   */
  focusMovesOnly?: boolean;
  focusMargin?: number;
  /** For a screen that places part of itself by its own rule: asked at each focus, false leaves the screen where it is. */
  revealEnabled?: () => boolean;
}

type InnerViewOwner = { getInnerViewRef?: () => unknown };

/** A ScrollView, vertical or sideways, that keeps its focused element whole on screen. */
export const TVScrollView = forwardRef<ScrollViewInstance, ScrollViewProps & TVScrollOwnProps>(function TVScrollView(
  { focusMargin = FOCUS_REVEAL_MARGIN, revealEnabled, focusMovesOnly, onScroll, onLayout, onContentSizeChange, scrollEventThrottle, children, ...rest },
  ref,
) {
  const inner = useRef<ScrollViewInstance>(null);
  useImperativeHandle(ref, () => inner.current as ScrollViewInstance, []);
  const sideways = rest.horizontal === true;
  const { reveal, track } = useRevealController(
    {
      contentNode: () => (inner.current as InnerViewOwner | null)?.getInnerViewRef?.(),
      scrollTo: (at) => inner.current?.scrollTo(sideways ? { x: at, animated: true } : { y: at, animated: true }),
    },
    focusMargin,
    revealEnabled,
    sideways,
  );
  return (
    <FocusRevealContext.Provider value={reveal}>
      <ScrollView
        scrollEnabled={focusMovesOnly ? false : undefined}
        {...rest}
        ref={inner}
        scrollEventThrottle={scrollEventThrottle ?? 32}
        onScroll={(e) => { track.scroll(e); onScroll?.(e); }}
        onLayout={(e) => { track.layout(e); onLayout?.(e); }}
        onContentSizeChange={(w, h) => { track.contentSize(w, h); onContentSizeChange?.(w, h); }}
      >
        {children}
      </ScrollView>
    </FocusRevealContext.Provider>
  );
});

// The room a list takes by default, kept for the empty state shown without it.
const EMPTY_LIST = { flexGrow: 1, flexShrink: 1 } as const;

type ScrollResponderOwner = { getScrollResponder?: () => InnerViewOwner | null | undefined };

/** A FlatList, vertical or sideways, that keeps its focused element whole on screen. */
function TVFlatListInner<T>(
  { focusMargin = FOCUS_REVEAL_MARGIN, onScroll, onLayout, onContentSizeChange, ...rest }: FlatListProps<T> & { focusMargin?: number },
  ref: React.ForwardedRef<FlatList<T>>,
) {
  const inner = useRef<FlatList<T>>(null);
  useImperativeHandle(ref, () => inner.current as FlatList<T>, []);
  const { reveal, track } = useRevealController(
    {
      contentNode: () => (inner.current as ScrollResponderOwner | null)?.getScrollResponder?.()?.getInnerViewRef?.(),
      scrollTo: (offset) => inner.current?.scrollToOffset({ offset, animated: true }),
    },
    focusMargin,
    undefined,
    rest.horizontal === true,
  );
  // An empty list is still a stop for the remote: it took the focus with
  // nothing lit, and no key left it. Its empty state is shown without it.
  const { data, ListEmptyComponent, ListHeaderComponent, ListFooterComponent, style, contentContainerStyle } = rest;
  if (!rest.horizontal && (!data || data.length === 0) && !ListHeaderComponent && !ListFooterComponent) {
    return (
      <View style={[EMPTY_LIST, style, contentContainerStyle]}>
        {React.isValidElement(ListEmptyComponent)
          ? ListEmptyComponent
          : ListEmptyComponent
            ? React.createElement(ListEmptyComponent as React.ComponentType)
            : null}
      </View>
    );
  }
  return (
    <FocusRevealContext.Provider value={reveal}>
      <FlatList
        {...rest}
        // With nothing in it, the list is not a stop for the remote either.
        scrollEnabled={!data || data.length === 0 ? false : rest.scrollEnabled}
        ref={inner}
        onScroll={(e) => { track.scroll(e); onScroll?.(e); }}
        onLayout={(e) => { track.layout(e); onLayout?.(e); }}
        onContentSizeChange={(w, h) => { track.contentSize(w, h); onContentSizeChange?.(w, h); }}
      />
    </FocusRevealContext.Provider>
  );
}

export const TVFlatList = forwardRef(TVFlatListInner) as <T>(
  props: FlatListProps<T> & { focusMargin?: number } & { ref?: React.Ref<FlatList<T>> },
) => React.ReactElement;
