import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { View, Text, FlatList, TextInput, ActivityIndicator, StyleSheet, useWindowDimensions } from "react-native";
import { RowEnd, TVScrollView } from "../../../src/components/FocusScroll";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useLocalSearchParams, useRouter, useFocusEffect, Stack } from "expo-router";
import { useTranslation } from "react-i18next";
import {
  useLibraryServiceGetLibrary,
  useLibraryServiceListMediaItems,
  hasMoreFromCursor,
  dedicatedRouteFor,
  IN_LIBRARY_SEARCH_LIMIT,
  useLibraryServiceListGenres,
  useLibraryServiceSearchMedia,
  usePlaybackServiceGetWatchHistory,
  libraryServiceListMediaItems,
  defaultTypeFilterFor,
  itemLabel,
  WATCH_HISTORY_OVERLAY_LIMIT,
} from "@evey/api";
import type {
  V1MediaItem,
  LibraryServiceListMediaItemsType,
  LibraryServiceListMediaItemsSortField,
  LibraryServiceListMediaItemsSortOrder,
  LibraryServiceSearchMediaType,
  LibraryServiceSearchMediaSortField,
  LibraryServiceSearchMediaSortOrder,
} from "@evey/api";
import { toast } from "@evey/store";
import { buildWatchProgressMaps, itemShowsWatched, itemPercent, videoStream, isHdrStream, resolutionLabel } from "@evey/client";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { QualityBadges } from "../../../src/components/QualityBadges";
import { RatingBadge } from "../../../src/components/RatingBadge";
import { FocusableCard } from "../../../src/components/FocusableCard";
import { artworkPx, artworkUrl } from "../../../src/lib/artwork";
import { PosterImage } from "../../../src/components/PosterImage";
import { useServerUrl } from "../../../src/hooks/useServerUrl";
import { useAuthHeaders } from "../../../src/hooks/useAuthenticatedImage";
import { useDebounce } from "../../../src/hooks/useDebounce";
import { CARD_WIDTH_GRID, POSTER_RATIO } from "../../../src/lib/tvLayout";
import { FOCUS_RING_WIDTH } from "../../../src/lib/focusRing";
import { HOME_SHORTCUT_INSET } from "../../../src/components/HomeShortcutButton";
import { canPlayAllForSelection, buildPlayAllQueue, pickRandomItem } from "../../../src/lib/librarySelection";
import { useMediaPrefetch } from "../../../src/hooks/useMediaPrefetch";
import { useAfterFirstPaint } from "../../../src/hooks/useAfterFirstPaint";
import { useGridColumns, DEEP_SCREEN_GRID_INSET } from "../../../src/hooks/useGridColumns";
import { buildMediaListParams, LIBRARY_DEFAULT_SORT_FIELD, LIBRARY_DEFAULT_SORT_ORDER, LIBRARY_PAGE_SIZE, LIBRARY_NEXT_PAGE_SIZE, libraryGridRow, libraryGridFit, librarySelectionSummary } from "../../../src/lib/libraryGrid";
import { FOCUS_ROW, FOCUS_ROW_CONTENT } from "../../../src/lib/focusRow";

// Room above the focused row for its focus zoom, kept when a row scrolls to
// the top of the list.
const GRID_TOP_INSET = 12;
// The search field and the filter chips are a third of the screen's first
// render on a small television, and nothing focuses them first: they render
// once the cards are on screen, in a box of the height they will take, measured
// the first time they render and remembered for the session (these styles' sum before).
const HEADER_HEIGHT_ESTIMATE = { movies: 194, shows: 259 } as const;
const measuredHeaderHeight: { movies?: number; shows?: number } = {};
// The next page is asked for when the focus is this many rows from the end:
// a row a second on the remote, and the page lands before the focus does.
const PAGE_AHEAD_ROWS = 3;
const CARD_WIDTH = CARD_WIDTH_GRID;
// A card's title takes two lines of a pinned height, reserved whether it
// wraps or not: every card of a row is then as tall as the arithmetic says,
// and the list can be cut to whole rows (see libraryGridFit).
const TITLE_LINE_HEIGHT = 20;
const TITLE_LINES = 2;
const TITLE_GAP = 8;
const ROW_GAP = 16;
// FocusableCard's zoom on the focused card.
const FOCUS_SCALE = 1.05;
// A card gives up at most a quarter of its width to show one more whole row.
const MIN_CARD_SCALE = 0.75;
// The screen's title bar, until the list's box is measured.
const TITLE_BAR_ESTIMATE = 56;
// The list's box, measured once and remembered for the session: a library
// opened after the first one lays its grid out at the right size on its first
// render, instead of on the estimate and then again, its columns changed and
// the list remounted, when the measure lands.
let measuredGridBox: number | undefined;
// The dedicated screens this app implements. A photo library now has its own
// grid and remote-driven slideshow (app/(auth)/photos), so it goes there
// instead of being browsed as a wall of poster-shaped cards whose detail page
// is built for video.
const TV_DEDICATED_ROUTES = ["/music", "/photos"];

const SORT_KEYS: Array<{ labelKey: string; value: LibraryServiceListMediaItemsSortField }> = [
  { labelKey: "media.library.titleSort", value: "MEDIA_SORT_FIELD_TITLE" },
  { labelKey: "media.library.year", value: "MEDIA_SORT_FIELD_YEAR" },
  { labelKey: "media.library.ratingSort", value: "MEDIA_SORT_FIELD_RATING" },
  { labelKey: "media.library.dateAdded", value: "MEDIA_SORT_FIELD_DATE_ADDED" },
];

const TYPE_KEYS: Array<{ labelKey: string; value: LibraryServiceListMediaItemsType }> = [
  { labelKey: "media.library.series", value: "MEDIA_ITEM_TYPE_SERIES" },
  { labelKey: "media.library.seasons", value: "MEDIA_ITEM_TYPE_SEASON" },
  { labelKey: "media.library.episodes", value: "MEDIA_ITEM_TYPE_EPISODE" },
];

/** The title block's height: two pinned lines, grown with the system font size. */
function titleBlockHeight(fontScale: number | undefined): number {
  return Math.ceil(TITLE_LINES * TITLE_LINE_HEIGHT * (fontScale || 1));
}

function tvLibKeyExtractor(item: V1MediaItem) {
  return item.id ?? "";
}

// No getItemLayout: the rows are not all the same height (a wrapped title, the
// margin under a row) and a declared height left the focused row a row short
// of the top; measured rows land exactly.

// --- Pure helpers (unit-tested in [libraryId].pure.test.ts) -----------------

export { buildMediaListParams, type BuildMediaListParamsInput } from "../../../src/lib/libraryGrid";

export interface BuildLibrarySearchParamsInput {
  libraryId: string;
  query: string;
  type?: LibraryServiceListMediaItemsType | "";
  genre?: string;
  sortField: LibraryServiceListMediaItemsSortField;
  sortOrder: LibraryServiceListMediaItemsSortOrder;
  limit: number;
}

// SearchMedia's type/sortField/sortOrder enums share the same string values
// as ListMediaItems's - the cast avoids importing/maintaining a parallel set
// of literals purely to satisfy two structurally-identical generated types.
export function buildLibrarySearchParams(input: BuildLibrarySearchParamsInput) {
  return {
    libraryId: input.libraryId,
    query: input.query,
    ...(input.type ? { type: input.type as unknown as LibraryServiceSearchMediaType } : {}),
    ...(input.genre ? { genre: input.genre } : {}),
    sortField: input.sortField as unknown as LibraryServiceSearchMediaSortField,
    sortOrder: input.sortOrder as unknown as LibraryServiceSearchMediaSortOrder,
    limit: input.limit,
  };
}

export { videoStream, isHdrStream, resolutionLabel };

// D-pad genre/sort/type filter: a row of focusable chips (same pattern as the
// search screen's ScopeTab) rather than a dropdown, which has no natural TV/
// remote affordance.
//
// Selected and focused are two states, drawn two ways: the focus ring is the
// accent too, so on an accent-filled chip it vanished and the viewer could not
// tell the chip they stood on from the chip in effect. Selected = accent fill
// and a check mark; focused = the text colour as fill, the label in the page's
// background colour; both = that focus fill keeping its check mark.
function Chip({ label, active, onPress, onFocus }: { label: string; active: boolean; onPress: () => void; onFocus?: () => void }) {
  const theme = useTheme();
  const [focused, setFocused] = useState(false);
  const handleFocus = useCallback(() => { setFocused(true); onFocus?.(); }, [onFocus]);
  const handleBlur = useCallback(() => setFocused(false), []);
  const fill = focused ? theme.colors.text : active ? theme.colors.accent : theme.colors.surface;
  const ink = focused ? theme.colors.bg : active ? theme.colors.onAccent : theme.colors.text;
  return (
    <FocusableCard
      onPress={onPress}
      onFocus={handleFocus}
      onBlur={handleBlur}
      style={[styles.chip, { backgroundColor: fill }]}
      accessibilityLabel={label}
      accessibilityState={{ selected: active }}
    >
      {active && <Ionicons name="checkmark" size={18} color={focused ? theme.colors.accent : ink} testID="chip-selected-mark" />}
      <Text style={{ color: ink, fontSize: 17, fontWeight: active ? "700" : "600" }} numberOfLines={1}>{label}</Text>
    </FocusableCard>
  );
}

// One card of the grid. Memoised, and every prop keeps its identity between
// the grid's renders: a FlatList hands its cells a fresh renderItem on each of
// its renders, and without this every mounted card was rebuilt with the grid.
const LibraryGridCard = memo(function LibraryGridCard({
  item,
  index,
  watched,
  percent,
  cardWidth,
  titleBlock,
  serverUrl,
  authHeaders,
  onFocusAt,
  onPressAt,
  onBlur,
  preferFocus,
  focusRequest,
  rowEnd,
}: {
  item: V1MediaItem;
  /** The card's place in the grid, handed back to onFocusAt. */
  index: number;
  watched: boolean;
  percent: number | undefined;
  cardWidth: number;
  titleBlock: number;
  serverUrl: string;
  authHeaders: { Authorization: string } | undefined;
  onFocusAt: (index: number, itemId: string | undefined) => void;
  onPressAt: (itemId: string | undefined) => void;
  onBlur: () => void;
  /** The card the remote starts on, until the viewer has moved in the grid. */
  preferFocus: boolean;
  /** Bumped to put the remote back on this card (see FocusableCard). */
  focusRequest: number;
  /** The last card of its row. */
  rowEnd: boolean;
}) {
  const theme = useTheme();
  const { t } = useTranslation();
  const itemId = item.id;
  const onPress = useCallback(() => onPressAt(itemId), [onPressAt, itemId]);
  const onFocus = useCallback(() => onFocusAt(index, itemId), [onFocusAt, index, itemId]);
  // Only a request made while this card is on screen is its own: one still
  // standing when the card is laid out again, scrolled back into the list,
  // would take the focus from wherever the viewer has gone since.
  const requestAtMount = useRef(focusRequest);  // Asked at the nominal width whatever the fit: the same URL as the
  // other grids, so the image cache serves it.
  const posterUri = item.id ? artworkUrl(serverUrl, item.id, "poster", artworkPx(CARD_WIDTH), item) : undefined;
  const blurhash = (item.artwork ?? []).find((a) => a.type === "ARTWORK_TYPE_PRIMARY")?.blurhash;
  const hasProgress = percent != null && percent > 0;
  return (
    <FocusableCard
      onPress={onPress}
      onFocus={onFocus}
      onBlur={onBlur}
      hasTVPreferredFocus={preferFocus}
      focusRequest={focusRequest !== requestAtMount.current ? focusRequest : 0}
      rowEnd={rowEnd}
      style={[styles.gridItem, { width: cardWidth }]}
      accessibilityLabel={itemLabel(item, t)}
    >
      <View style={[styles.poster, { width: cardWidth, height: cardWidth * POSTER_RATIO, borderRadius: theme.radii.sm, backgroundColor: theme.colors.surface, overflow: "hidden" }]}>
        {posterUri ? (
          <PosterImage uri={posterUri} headers={authHeaders} style={StyleSheet.absoluteFill} blurhash={blurhash} recyclingKey={item.id} priority="high" />
        ) : (
          <Text style={{ color: theme.colors.textMuted, fontSize: 17 }}>?</Text>
        )}

        <RatingBadge rating={item.communityRating} bottom={hasProgress ? 14 : 6} />

        <QualityBadges streams={item.streams} bottom={hasProgress ? 14 : 6} />

        {item.id && (
          <View
            style={[
              styles.watchedBadge,
              { backgroundColor: watched ? theme.colors.success : theme.colors.overlay },
            ]}
            pointerEvents="none"
          >
            <Ionicons name="checkmark" size={12} color={watched ? theme.colors.onSuccess : theme.colors.textMuted} />
          </View>
        )}

        {hasProgress && (
          <View style={[styles.progressTrack, { backgroundColor: theme.colors.border }]} pointerEvents="none">
            <View style={[styles.progressFill, { width: `${Math.min(100, Math.max(0, percent))}%`, backgroundColor: theme.colors.accent }]} />
          </View>
        )}
      </View>
      <Text style={[styles.title, { color: theme.colors.text, height: titleBlock }]} numberOfLines={TITLE_LINES}>
        {itemLabel(item, t)}
      </Text>
    </FocusableCard>
  );
});

export default function LibraryDetailScreen() {
  const { prefetchOnFocus, cancelPrefetch } = useMediaPrefetch();
  // The list shows whole rows only: its box is measured, the home shortcut's
  // band is taken off it, and the cards and the list's height are fitted to
  // what is left (see libraryGridFit). Estimated from the window until then.
  const { height: windowHeight, fontScale } = useWindowDimensions();
  const [gridBoxHeight, setGridBoxHeight] = useState(measuredGridBox ?? 0);
  const fit = useMemo(
    () =>
      libraryGridFit({
        availableHeight: (gridBoxHeight || windowHeight - TITLE_BAR_ESTIMATE) - HOME_SHORTCUT_INSET,
        nominalCardWidth: CARD_WIDTH,
        posterRatio: POSTER_RATIO,
        ring: FOCUS_RING_WIDTH,
        titleGap: TITLE_GAP,
        titleBlock: titleBlockHeight(fontScale),
        rowGap: ROW_GAP,
        topInset: GRID_TOP_INSET,
        focusScale: FOCUS_SCALE,
        minScale: MIN_CARD_SCALE,
      }),
    [gridBoxHeight, windowHeight, fontScale],
  );
  const cardWidth = fit.cardWidth;
  const numColumns = useGridColumns(cardWidth, DEEP_SCREEN_GRID_INSET);  const { libraryId } = useLocalSearchParams<{ libraryId: string }>();
  const theme = useTheme();
  const { t } = useTranslation();
  const router = useRouter();
  const serverUrl = useServerUrl();
  const authHeaders = useAuthHeaders();
  const [cursor, setCursor] = useState("");
  const [allItems, setAllItems] = useState<V1MediaItem[]>([]);
  const [hasMore, setHasMore] = useState(true);
  const [genre, setGenre] = useState("");
  // null until the viewer picks a type: the library's own default applies.
  const [pickedType, setTypeFilter] = useState<LibraryServiceListMediaItemsType | "" | null>(null);
  const [sortField, setSortField] = useState<LibraryServiceListMediaItemsSortField>(LIBRARY_DEFAULT_SORT_FIELD);
  const [sortOrder, setSortOrder] = useState<LibraryServiceListMediaItemsSortOrder>(LIBRARY_DEFAULT_SORT_ORDER);
  const [searchText, setSearchText] = useState("");
  const [searchFocused, setSearchFocused] = useState(false);
  // The genre row scrolls sideways under the remote: a chevron at its end says
  // so while chips are still hidden past the edge. Measured, not guessed from a count.
  const [genreRowWidth, setGenreRowWidth] = useState(0);
  const [genreContentWidth, setGenreContentWidth] = useState(0);
  const [genreScrollX, setGenreScrollX] = useState(0);
  const moreGenresRight = genreContentWidth > genreRowWidth + 1 && genreScrollX + genreRowWidth < genreContentWidth - 8;
  const debouncedSearch = useDebounce(searchText, 300);
  const [shuffling, setShuffling] = useState(false);
  // Ref latch, not just the state flag: a second remote OK press before the
  // setShuffling(true) re-render would read the old state and slip a second
  // probe + navigation through. The ref updates synchronously, closing that
  // window (FocusableCard has no disabled prop to fall back on).
  const shufflingRef = useRef(false);
  const prevDataRef = useRef<unknown>(null);

  const { data: library, isError: isLibraryError, refetch: refetchLibrary } = useLibraryServiceGetLibrary(libraryId ?? "");
  const isShowLibrary = library?.type === "LIBRARY_TYPE_SHOWS";
  // A shows library opens on its series, a movies library on its movies, as
  // on web and mobile: unfiltered, the grid listed every season and episode.
  const defaultType = defaultTypeFilterFor(library?.type);
  const typeFilter = pickedType ?? defaultType;

  // A music library holds no media_items, so browsing it here renders an empty
  // grid over a full library. Send it to the music screen instead, as web has
  // always done. replace(), so the empty grid is not left as a back target.
  const dedicated = dedicatedRouteFor(library?.type, TV_DEDICATED_ROUTES);
  useEffect(() => {
    if (dedicated) router.replace(dedicated);
  }, [dedicated, router]);
  const { data: genresData } = useLibraryServiceListGenres(libraryId ?? "", {
    query: { enabled: !!libraryId },
  });
  const genres = genresData?.genres ?? [];

  const trimmedSearch = debouncedSearch.trim();
  const searchActive = trimmedSearch.length > 0;
  const hasActiveFilters = Boolean(genre || typeFilter !== defaultType || searchActive);

  const { data, isLoading, isError, isFetching, refetch } = useLibraryServiceListMediaItems(
    buildMediaListParams({ libraryId: libraryId ?? "", type: typeFilter, genre, sortField, sortOrder, cursor, pageSize: cursor ? LIBRARY_NEXT_PAGE_SIZE : LIBRARY_PAGE_SIZE }),
    {
      query: {
        enabled: !!libraryId && !!library && !searchActive,
        // See mobile: one cache key per cursor, and a spent cursor is never
        // read again, so don't let superseded pages pile up next to allItems.
        gcTime: 30_000,
      },
    },
  );

  const {
    data: searchData,
    isLoading: isSearchLoading,
    isError: isSearchError,
    refetch: refetchSearch,
  } = useLibraryServiceSearchMedia(
    buildLibrarySearchParams({ libraryId: libraryId ?? "", query: trimmedSearch, type: typeFilter, genre, sortField, sortOrder, limit: IN_LIBRARY_SEARCH_LIMIT }),
    { query: { enabled: searchActive && !!libraryId } },
  );

  // Watched/progress overlay data, same source used by the history screen.
  // Fetched at a generous limit so the map covers everything likely to be
  // visible in one library, mirroring mobile's equivalent (limit: 500).
  // Asked once the grid's first page is on screen: its 500 entries used to be
  // parsed on the JS thread while the posters were still waiting.
  const gridPainted = useAfterFirstPaint(data ? libraryId : undefined);
  const headerKind = isShowLibrary ? "shows" : "movies";
  const headerReady = gridPainted;
  const { data: watchHistoryData } = usePlaybackServiceGetWatchHistory(
    { limit: WATCH_HISTORY_OVERLAY_LIMIT },
    { query: { enabled: !!libraryId && gridPainted, staleTime: 30_000 } },
  );
  // Memoised: built on every render, the maps gave renderItem a new identity
  // each time and the list re-rendered every visible card with the screen.
  const { watchedMap, percentMap } = useMemo(
    () => buildWatchProgressMaps(watchHistoryData?.items ?? []),
    [watchHistoryData?.items],
  );

  // Reset pagination when a filter/sort param changes. Declared BEFORE the
  // accumulate effect ON PURPOSE: React runs effects in declaration order, so
  // on the render where a filter flips to a value whose page-1 is already cached
  // (query resolves synchronously), this clear must run FIRST and the
  // accumulate effect repopulates SECOND. The reverse order let the accumulate
  // fill allItems and this clear wipe it to [] with no re-run (its [data,page]
  // deps were unchanged) - a persistent empty grid on the common peek-a-facet-
  // then-back-to-default flow over a static library.
  useEffect(() => {
    setCursor("");
    setAllItems([]);
    setHasMore(true);
    prevDataRef.current = null;
  }, [genre, typeFilter, sortField, sortOrder]);

  useEffect(() => {
    if (!data || data === prevDataRef.current) return;
    prevDataRef.current = data;
    const newItems = data.items ?? [];
    if (!cursor) {
      // The very array displayItems already shows, not a copy (see firstPage).
      setAllItems(newItems);
    } else {
      setAllItems((prev) => [...prev, ...newItems]);
    }
    setHasMore(hasMoreFromCursor(data.pagination));
  }, [data, cursor]);

  // The first page shows the render it lands on: the accumulate effect below
  // then stores that same array, so the list's data keeps its identity and
  // no card renders twice.
  const firstPage = !cursor && allItems.length === 0 ? data?.items : undefined;
  const displayItems = useMemo(
    () => (searchActive ? (searchData?.items ?? []) : (firstPage ?? allItems)),
    [searchActive, searchData?.items, firstPage, allItems],
  );

  // Shuffle play: with a search or type/genre facet active, shuffle among
  // what's actually on screen so the pick honors it. With no facet, shuffle
  // the WHOLE library via a random page offset (pageSize 1) rather than the
  // loaded slice - the genre/type filter, if any, still applies server-side
  // since it's baked into the probe request.
  const handleShuffle = useCallback(async () => {
    if (shufflingRef.current || !libraryId) return;
    shufflingRef.current = true;
    setShuffling(true);
    try {
      if (searchActive) {
        // The search page has no cursor to page through - it IS the full
        // result set for this query, so picking within it is not the
        // pagination trap the whole-library path below avoids.
        const pick = pickRandomItem(displayItems);
        if (!pick) { toast.info(t("common.shuffleEmpty")); return; }
        if (pick.id) router.push(`/player/${pick.id}`);
        else toast.error(t("common.shuffleFailed"));
        return;
      }
      // A series or a season has no stream of its own: a shows library
      // shuffles among its episodes, whatever level the grid shows.
      const shuffleType = isShowLibrary && typeFilter !== "MEDIA_ITEM_TYPE_EPISODE" ? "MEDIA_ITEM_TYPE_EPISODE" : typeFilter;
      const base = { libraryId, ...(shuffleType ? { type: shuffleType } : {}), ...(genre ? { genre } : {}) };
      const probe = await libraryServiceListMediaItems({ ...base, "pagination.page": 1, "pagination.pageSize": 1 });
      const total = probe.pagination?.totalItems ?? 0;
      if (total === 0) { toast.info(t("common.shuffleEmpty")); return; }
      const randomPage = Math.floor(Math.random() * total) + 1;
      const res = randomPage === 1
        ? probe
        : await libraryServiceListMediaItems({ ...base, "pagination.page": randomPage, "pagination.pageSize": 1 });
      const pick = res.items?.[0];
      if (pick?.id) router.push(`/player/${pick.id}`);
      else toast.error(t("common.shuffleFailed"));
    } catch {
      toast.error(t("common.shuffleFailed"));
    } finally {
      shufflingRef.current = false;
      setShuffling(false);
    }
  }, [libraryId, genre, typeFilter, isShowLibrary, searchActive, displayItems, router, t]);

  // A series or a season has no video stream of its own, so "play all" only
  // makes sense once the on-screen selection is directly playable: always on
  // a movies library, and on a shows library only once the type filter has
  // narrowed the view down to episodes. Elsewhere the control is not shown at
  // all, rather than surfaced as a button that always no-ops.
  const canPlayAll = canPlayAllForSelection(isShowLibrary, typeFilter);

  // Only the first entry of the built queue is actually navigated to today:
  // the player has no way to consume a queue beyond that (its own "up next"
  // is series continuity, unrelated to this screen's sort/filter). The full
  // ordered queue is still built here, in one place, ready to be handed to
  // the player wholesale if it grows that capability later.
  const handlePlayAll = useCallback(() => {
    const queue = buildPlayAllQueue(displayItems);
    const first = queue[0];
    if (!first) { toast.info(t("common.playAllEmpty")); return; }
    router.push(`/player/${first}`);
  }, [displayItems, router, t]);

  const handleEndReached = useCallback(() => {
    if (searchActive) return; // search returns a single fixed-size page, no cursor to page through
    // A short first page reads as "end reached" the moment the list mounts:
    // the next pages wait until that page is on screen, or their parsing
    // held the first paint back.
    if (!gridPainted) return;
    // Guarding on isFetching and on the cursor actually changing keeps a held-
    // down remote from firing the same cursor twice before the fetch resolves.
    const next = data?.pagination?.nextCursor;
    if (!isFetching && hasMore && next && next !== cursor) setCursor(next);
  }, [searchActive, gridPainted, isFetching, hasMore, data, cursor]);

  // The remote drives the grid: a focused card brings its row to the top (the
  // native scroll-into-view left a row half hidden under the screen's edge)
  // and, near the last rows, asks for the next page, since the list hardly
  // scrolls. With columns the list indexes ROWS, not cards. The filters are
  // the list's header: they scroll away with the first row, which leaves the
  // grid the whole screen, and come back when the focus goes up to them.
  const listRef = useRef<FlatList<V1MediaItem>>(null);
  const itemCount = displayItems.length;
  const onCardFocus = useCallback(
    (index: number) => {
      listRef.current?.scrollToIndex({ index: libraryGridRow(index, numColumns), viewPosition: 0, viewOffset: GRID_TOP_INSET, animated: true });
      if (index >= itemCount - numColumns * PAGE_AHEAD_ROWS) handleEndReached();
    },
    [itemCount, numColumns, handleEndReached],
  );
  const revealHeader = useCallback(() => {
    listRef.current?.scrollToOffset({ offset: 0, animated: true });
  }, []);

  // onCardFocus changes with every page and every fetch state: read through a
  // ref, so the cards' handlers keep one identity and a re-render of the grid
  // (a page landing, the watch history answering) leaves unchanged cards alone.
  const latest = useRef({ onCardFocus, prefetchOnFocus, router });
  latest.current = { onCardFocus, prefetchOnFocus, router };
  // Back from a title, the remote returns to the card it left, on the row it
  // left: the first card kept claiming the focus, and its focus scrolled the
  // grid back to the top. The first card claims it only until the viewer has
  // moved, and the card left is asked to take it when the screen comes back.
  const lastFocusedIndex = useRef<number | null>(null);
  const [gridEntered, setGridEntered] = useState(false);
  const [refocus, setRefocus] = useState({ index: -1, request: 0 });
  const onFocusAt = useCallback((index: number, itemId: string | undefined) => {
    lastFocusedIndex.current = index;
    setGridEntered(true);
    latest.current.onCardFocus(index);
    latest.current.prefetchOnFocus(itemId);
  }, []);
  // Set by a press on a card only: back from the player opened by the header's
  // buttons, the focus belongs to that button, not to the grid.
  const returnTo = useRef<number | null>(null);
  // Under a title opened over it, this screen is laid out in a shorter box
  // (the band of the home shortcut): measured then, the grid changed its
  // column count, was rebuilt from its first card, and rebuilt again on the
  // way back - the place in the list was lost twice. Only the screen in front
  // measures its box.
  const inFront = useRef(true);
  useFocusEffect(
    useCallback(() => {
      inFront.current = true;
      const index = returnTo.current;
      returnTo.current = null;
      if (index !== null) setRefocus((r) => ({ index, request: r.request + 1 }));
      return () => {
        inFront.current = false;
      };
    }, []),
  );
  // Another selection is another grid: nothing of the last one is returned to,
  // and its first card is where the remote starts again.
  useEffect(() => {
    lastFocusedIndex.current = null;
    returnTo.current = null;
    setGridEntered(false);
    setRefocus((r) => (r.index === -1 ? r : { index: -1, request: r.request }));
  }, [genre, typeFilter, sortField, sortOrder, trimmedSearch]);
  const onPressAt = useCallback((itemId: string | undefined) => {
    returnTo.current = lastFocusedIndex.current;
    latest.current.router.push(`/media/${itemId}`);
  }, []);

  const titleBlock = titleBlockHeight(fontScale);
  const renderItem = useCallback(
    ({ item, index }: { item: V1MediaItem; index: number }) => (
      <LibraryGridCard
        item={item}
        index={index}
        watched={itemShowsWatched(item, watchedMap)}
        percent={itemPercent(item, percentMap) || undefined}
        cardWidth={cardWidth}
        titleBlock={titleBlock}
        serverUrl={serverUrl}
        authHeaders={authHeaders}
        onFocusAt={onFocusAt}
        onPressAt={onPressAt}
        onBlur={cancelPrefetch}
        preferFocus={index === 0 && !gridEntered}
        focusRequest={refocus.index === index ? refocus.request : 0}
        rowEnd={index % numColumns === numColumns - 1}
      />
    ),
    [watchedMap, percentMap, cardWidth, titleBlock, serverUrl, authHeaders, onFocusAt, onPressAt, cancelPrefetch, gridEntered, refocus, numColumns],
  );

  // The list waits for the library's type (its default filter): until then
  // the grid is loading, and a library that fails to load is an error, not
  // an empty library.
  const activeIsLoading = searchActive ? isSearchLoading : isLoading || (!library && !isLibraryError);
  const activeIsError = searchActive ? isSearchError : isError || (!library && isLibraryError);
  const activeRefetch = searchActive ? refetchSearch : library ? refetch : refetchLibrary;
  const isFirstPage = searchActive ? true : cursor === "";

  // What the grid shows, in the title bar: the filters scroll away with the
  // first row, and this line is how the viewer still knows what is in effect.
  const selectionSummary = librarySelectionSummary({
    genre: genre || undefined,
    type: typeFilter ? t(TYPE_KEYS.find((k) => k.value === typeFilter)?.labelKey ?? "") : undefined,
    sort: t(SORT_KEYS.find((k) => k.value === sortField)?.labelKey ?? ""),
    ascending: sortOrder === "SORT_ORDER_ASC",
  });

  const listHeader = headerReady ? (
    <View onLayout={(e) => { measuredHeaderHeight[headerKind] = e.nativeEvent.layout.height; }}>
      <RowEnd style={styles.searchRow}>
        <TextInput
          style={[
            styles.searchInput,
            {
              backgroundColor: theme.colors.surface,
              color: theme.colors.text,
              borderRadius: theme.radii.md,
              borderColor: searchFocused ? theme.colors.accent : theme.colors.border,
            },
          ]}
          placeholder={t("media.library.filterByName")}
          placeholderTextColor={theme.colors.textMuted}
          value={searchText}
          onChangeText={setSearchText}
          autoCapitalize="none"
          autoCorrect={false}
          returnKeyType="search"
          onFocus={() => { setSearchFocused(true); revealHeader(); }}
          onBlur={() => setSearchFocused(false)}
          accessibilityLabel={t("media.library.filterByName")}
        />
        {/* By the search field, not at the end of the genre row, where they
            read as the row's last chips and hid that the genres went on. */}
        {canPlayAll && (
          <FocusableCard
            onPress={handlePlayAll}
            onFocus={revealHeader}
            style={[styles.shuffleBtn, { backgroundColor: theme.colors.surface }]}
            accessibilityLabel={t("common.playAll")}
          >
            <Ionicons name="play" size={24} color={theme.colors.text} />
            <Text style={[styles.btnLabel, { color: theme.colors.text }]} numberOfLines={1}>{t("common.playAll")}</Text>
          </FocusableCard>
        )}
        <FocusableCard
          onPress={handleShuffle}
          onFocus={revealHeader}
          style={[styles.shuffleBtn, { backgroundColor: theme.colors.surface }]}
          accessibilityLabel={t("common.shufflePlay")}
        >
          {shuffling ? (
            <ActivityIndicator color={theme.colors.accent} size="small" />
          ) : (
            <Ionicons name="shuffle" size={24} color={theme.colors.text} />
          )}
          <Text style={[styles.btnLabel, { color: theme.colors.text }]} numberOfLines={1}>{t("common.shufflePlay")}</Text>
        </FocusableCard>
      </RowEnd>

      <RowEnd style={styles.toolbar}>
        <TVScrollView
          horizontal
          showsHorizontalScrollIndicator={false}
          style={styles.focusRow}
          contentContainerStyle={styles.focusRowContent}
          onLayout={(e) => setGenreRowWidth(e.nativeEvent.layout.width)}
          onContentSizeChange={(w) => setGenreContentWidth(w)}
          onScroll={(e) => setGenreScrollX(e.nativeEvent.contentOffset.x)}
          scrollEventThrottle={50}
        >
          <Chip label={t("media.search.allGenres") || "All"} active={!genre} onPress={() => setGenre("")} onFocus={revealHeader} />
          {genres.map((g) => (
            <Chip key={g} label={g} active={genre === g} onPress={() => setGenre(genre === g ? "" : g)} onFocus={revealHeader} />
          ))}
        </TVScrollView>
        {moreGenresRight && (
          <View style={[styles.moreHint, { backgroundColor: theme.colors.surface }]} accessible={false} testID="more-genres-hint">
            <Ionicons name="chevron-forward" size={22} color={theme.colors.textMuted} />
          </View>
        )}
      </RowEnd>

      <RowEnd style={styles.toolbar}>
        <TVScrollView horizontal showsHorizontalScrollIndicator={false} style={styles.focusRow} contentContainerStyle={styles.focusRowContent}>
          {SORT_KEYS.map((s) => (
            <Chip key={s.value} label={t(s.labelKey)} active={sortField === s.value} onPress={() => setSortField(s.value)} onFocus={revealHeader} />
          ))}
        </TVScrollView>
        <FocusableCard
          onPress={() => setSortOrder(sortOrder === "SORT_ORDER_ASC" ? "SORT_ORDER_DESC" : "SORT_ORDER_ASC")}
          onFocus={revealHeader}
          style={[styles.shuffleBtn, { backgroundColor: theme.colors.surface }]}
          accessibilityLabel={sortOrder === "SORT_ORDER_ASC" ? t("common.sortAscending") : t("common.sortDescending")}
        >
          <Ionicons name={sortOrder === "SORT_ORDER_ASC" ? "arrow-up" : "arrow-down"} size={22} color={theme.colors.text} />
        </FocusableCard>
      </RowEnd>

      {isShowLibrary && (
        <RowEnd style={styles.toolbar}>
          <TVScrollView horizontal showsHorizontalScrollIndicator={false} style={styles.focusRow} contentContainerStyle={styles.focusRowContent}>
            <Chip label={t("media.search.all") || "All"} active={!typeFilter} onPress={() => setTypeFilter("")} onFocus={revealHeader} />
            {TYPE_KEYS.map((tk) => (
              <Chip key={tk.value} label={t(tk.labelKey)} active={typeFilter === tk.value} onPress={() => setTypeFilter(typeFilter === tk.value ? "" : tk.value)} onFocus={revealHeader} />
            ))}
          </TVScrollView>
        </RowEnd>
      )}
    </View>
  ) : (
    <View style={{ height: measuredHeaderHeight[headerKind] ?? HEADER_HEIGHT_ESTIMATE[headerKind] }} />
  );

  return (
    <View style={[styles.container, { backgroundColor: theme.colors.bg }]}>
      <Stack.Screen
        options={{
          headerShown: true,
          title: library?.name ?? t("media.library.title"),
          headerStyle: { backgroundColor: theme.colors.surface },
          headerTintColor: theme.colors.text,
          headerRight: () => (
            <Text style={[styles.summary, { color: theme.colors.textMuted }]} numberOfLines={1} testID="library-selection-summary">
              {selectionSummary}
            </Text>
          ),
        }}
      />
      {activeIsError ? (
        <View style={{ flex: 1, justifyContent: "center", alignItems: "center" }}>
          <Text style={{ color: theme.colors.textMuted, fontSize: 20, marginBottom: 12 }}>{t("common.loadError")}</Text>
          {/* A plain Pressable has no hasTVPreferredFocus, so nothing on this
              error state claims initial remote focus - stranding the D-pad.
              FocusableCard matches every other retry action in this app. */}
          <FocusableCard onPress={() => activeRefetch()} hasTVPreferredFocus accessibilityLabel={t("common.retry")}>
            <Text style={{ color: theme.colors.accent, fontSize: 18 }}>{t("common.retry")}</Text>
          </FocusableCard>
        </View>
      ) : (
        // The box the list may take; the list itself is cut to whole rows
        // above the home shortcut's band, which stays clear under it.
        <View style={{ flex: 1 }} onLayout={(e) => {
          if (!inFront.current) return;
          measuredGridBox = e.nativeEvent.layout.height;
          setGridBoxHeight(measuredGridBox);
        }}>
          <FlatList
            ref={listRef}
            // A list cannot change its column count in place.
            key={numColumns}
            style={{ height: fit.listHeight, flexGrow: 0 }}
            data={displayItems}
            keyExtractor={tvLibKeyExtractor}
            renderItem={renderItem}
            numColumns={numColumns}
            // An element, not a component: the filters keep their native views,
            // and the focus on a chip, while the page under them reloads.
            ListHeaderComponent={listHeader}
            // The bottom padding is the focused card's zoom: scrolled to its
            // end, the list shows its last rows whole, as it does at the top.
            contentContainerStyle={{ paddingHorizontal: 24, paddingTop: GRID_TOP_INSET, paddingBottom: fit.zoomOverhang }}
            columnWrapperStyle={{ gap: 12, marginBottom: ROW_GAP }}
            onEndReached={handleEndReached}
            onEndReachedThreshold={2}
            // A row not measured yet (far past the rendered window): scroll
            // by the average row and let the list try again once it is.
            onScrollToIndexFailed={(info) => {
              listRef.current?.scrollToOffset({ offset: info.averageItemLength * info.index, animated: false });
              setTimeout(() => listRef.current?.scrollToIndex({ index: info.index, viewPosition: 0, viewOffset: GRID_TOP_INSET, animated: true }), 100);
            }}
            initialNumToRender={10}
            maxToRenderPerBatch={15}
            windowSize={5}
            // The focused row sits at the top, so the row above is off screen:
            // clipped away it had no native view for Up to land on, and the
            // press scrolled the list instead of moving the focus.
            removeClippedSubviews={false}
            ListFooterComponent={
              isFetching && !isFirstPage && !searchActive ? (
                <ActivityIndicator color={theme.colors.accent} style={{ marginVertical: 24 }} />
              ) : undefined
            }
            // The first page loads under the filters, which stay where they
            // are: a filter change keeps the focus on the chip pressed.
            ListEmptyComponent={
              activeIsLoading && isFirstPage ? (
                <View style={styles.center}>
                  <ActivityIndicator color={theme.colors.accent} size="large" />
                </View>
              ) : (
                <View style={styles.center}>
                  <Text style={{ color: theme.colors.textMuted, fontSize: 20 }}>
                    {hasActiveFilters ? t("media.library.noItemsFiltered") : t("common.noItems")}
                  </Text>
                </View>
              )
            }
          />
        </View>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1 },
  center: { flex: 1, justifyContent: "center", alignItems: "center", paddingTop: 80 },
  searchRow: {
    flexDirection: "row",
    alignItems: "center",
    gap: 12,
    paddingHorizontal: 24,
    marginTop: 16,
  },
  searchInput: {
    flex: 1,
    paddingHorizontal: 20,
    paddingVertical: 9,
    fontSize: 17,
    borderWidth: 3,
  },
  moreHint: {
    width: 36,
    height: 36,
    borderRadius: 18,
    alignItems: "center",
    justifyContent: "center",
  },
  focusRow: { flex: 1, ...FOCUS_ROW },
  focusRowContent: { gap: 10, ...FOCUS_ROW_CONTENT },
  toolbar: {
    flexDirection: "row",
    alignItems: "center",
    paddingHorizontal: 24,
    paddingTop: 16,
    gap: 12,
  },
  chip: {
    flexDirection: "row",
    alignItems: "center",
    gap: 6,
    paddingHorizontal: 20,
    paddingVertical: 10,
  },
  shuffleBtn: {
    flexDirection: "row",
    alignItems: "center",
    gap: 8,
    paddingHorizontal: 20,
    paddingVertical: 10,
    flexShrink: 1,
  },
  // A long translation shrinks the button's label to one line instead of
  // pushing the row past the screen's edge.
  btnLabel: { fontSize: 17, fontWeight: "600", flexShrink: 1 },
  summary: { fontSize: 17, maxWidth: 520, marginRight: 24 },
  gridItem: { alignItems: "center" },
  poster: {
    justifyContent: "center",
    alignItems: "center",
  },
  title: { fontSize: 15, lineHeight: TITLE_LINE_HEIGHT, fontWeight: "500", marginTop: TITLE_GAP, textAlign: "center", alignSelf: "stretch" },
  watchedBadge: {
    position: "absolute",
    top: 6,
    right: 6,
    width: 20,
    height: 20,
    borderRadius: 10,
    justifyContent: "center",
    alignItems: "center",
  },
  progressTrack: {
    position: "absolute",
    bottom: 0,
    left: 0,
    right: 0,
    height: 4,
  },
  progressFill: { height: "100%" },
});
