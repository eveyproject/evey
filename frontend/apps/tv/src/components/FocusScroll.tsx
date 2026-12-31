import React, { createContext, forwardRef, useCallback, useContext, useImperativeHandle, useMemo, useRef } from "react";
import {
  FlatList,
  Pressable,
  ScrollView,
  type FlatListProps,
  type LayoutChangeEvent,
  type NativeScrollEvent,
  type NativeSyntheticEvent,
  type PressableProps,
  type ViewInstance,
  type ScrollViewInstance,
  type ScrollViewProps,
} from "react-native";
import { FOCUS_REVEAL_MARGIN, focusRevealOffset } from "../lib/focusReveal";

// A screen that scrolls up and down keeps the focused element whole on screen,
// with room around it: the element tells the nearest of these scrollers it
// took the focus, and the scroller moves if the element is cut or flush with
// an edge. A sideways row inside one is left to the platform; its cards still
// reach the scroller around the row.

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
        reveal(e.currentTarget);
        onFocus?.(e);
      }}
    />
  );
});

/** For what is drawn over the page (a dialog): its elements do not scroll the page behind it. */
export function FocusRevealBoundary({ children }: { children: React.ReactNode }) {
  return <FocusRevealContext.Provider value={null}>{children}</FocusRevealContext.Provider>;
}

interface Scroller {
  /** The view the content is laid in: elements are measured against it. */
  contentNode: () => unknown;
  scrollTo: (offset: number) => void;
}

function useRevealController(scroller: Scroller, margin: number) {
  const state = useRef({ offset: 0, viewport: 0, content: 0 });
  const scrollerRef = useRef(scroller);
  scrollerRef.current = scroller;
  const reveal = useCallback<Reveal>(
    (target) => {
      const node = target as Measurable | null;
      const content = scrollerRef.current.contentNode();
      if (!node?.measureLayout || !content) return;
      node.measureLayout(
        content,
        (_x, y, _w, height) => {
          const next = focusRevealOffset({
            itemStart: y,
            itemSize: height,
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
    [margin],
  );
  const track = useMemo(
    () => ({
      scroll: (e: NativeSyntheticEvent<NativeScrollEvent>) => {
        state.current.offset = e.nativeEvent.contentOffset.y;
      },
      layout: (e: LayoutChangeEvent) => {
        state.current.viewport = e.nativeEvent.layout.height;
      },
      contentSize: (_w: number, h: number) => {
        state.current.content = h;
      },
    }),
    [],
  );
  return { reveal, track };
}

type InnerViewOwner = { getInnerViewRef?: () => unknown };

/** A vertical ScrollView that keeps its focused element whole on screen. */
export const TVScrollView = forwardRef<ScrollViewInstance, ScrollViewProps & { focusMargin?: number }>(function TVScrollView(
  { focusMargin = FOCUS_REVEAL_MARGIN, onScroll, onLayout, onContentSizeChange, scrollEventThrottle, children, ...rest },
  ref,
) {
  const inner = useRef<ScrollViewInstance>(null);
  useImperativeHandle(ref, () => inner.current as ScrollViewInstance, []);
  const { reveal, track } = useRevealController(
    {
      contentNode: () => (inner.current as InnerViewOwner | null)?.getInnerViewRef?.(),
      scrollTo: (y) => inner.current?.scrollTo({ y, animated: true }),
    },
    focusMargin,
  );
  return (
    <FocusRevealContext.Provider value={reveal}>
      <ScrollView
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

type ScrollResponderOwner = { getScrollResponder?: () => InnerViewOwner | null | undefined };

/** A vertical FlatList that keeps its focused element whole on screen. */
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
  );
  return (
    <FocusRevealContext.Provider value={reveal}>
      <FlatList
        {...rest}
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
