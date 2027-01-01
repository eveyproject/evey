import { memo, useMemo, useState, useEffect, useRef, useCallback } from "react";
import { displayTitle } from "@evey/api";
import { View, Text, StyleSheet, Animated, DeviceEventEmitter, useWindowDimensions, TVFocusGuideView, type ScrollViewInstance } from "react-native";
import { Image } from "expo-image";
import { router, useLocalSearchParams } from "expo-router";
import { useTranslation } from "react-i18next";
import { keepPreviousData, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import Ionicons from "@expo/vector-icons/Ionicons";
import {
  usePlaybackServiceGetResumeItems,
  useLibraryServiceListMediaItems,
  useLibraryServiceListLibraries,
  useFeedServiceGetFeedConfig,
  useFeedServiceRecommended,
  useNotificationServiceGetUnreadCount,
  getNotificationServiceGetUnreadCountQueryKey,
  getLibraryServiceListMediaItemsQueryOptions,
  getMusicServiceGetAlbumsQueryOptions,
  getPhotoServiceListPhotoAlbumsQueryOptions,
  eveyFetch,
} from "@evey/api";
import type { LibraryServiceListMediaItemsParams, V1ListMediaItemsResponse, V1MediaItem } from "@evey/api";
import { useRowPages } from "../../../src/hooks/useRowPages";
import { useAuthStore, useDemoStore } from "@evey/store";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { useServerUrl } from "../../../src/hooks/useServerUrl";
import { useAuthHeaders } from "../../../src/hooks/useAuthenticatedImage";
import { mediaTypeLabelKey } from "../../../src/lib/mediaTypeLabel";
import { musicAlbumHref } from "../../../src/lib/musicRoutes";
import { progressPercent } from "../../../src/lib/progressPercent";
import { artworkPx, artworkUrl } from "../../../src/lib/artwork";
import { PosterImage, type PosterPriority } from "../../../src/components/PosterImage";
import { ScreenState } from "../../../src/components/ScreenState";
import { FeedCustomizePanel } from "../../../src/components/FeedCustomizePanel";
import { FocusableCard } from "../../../src/components/FocusableCard";
import { TVFlatList, TVScrollView } from "../../../src/components/FocusScroll";
import { FOCUS_REVEAL_MARGIN } from "../../../src/lib/focusReveal";
import { QualityBadges } from "../../../src/components/QualityBadges";
import { RatingBadge } from "../../../src/components/RatingBadge";
import { PluginSlot } from "../../../src/features/plugins/PluginSlot";
import { CARD_WIDTH_FEATURED, POSTER_RATIO, GRID_GAP, homeWidgetBudget } from "../../../src/lib/tvLayout";
import { HOME_LIBRARY_ROW_PAGE_SIZE } from "../../../src/lib/homeLibraryRows";
import { useCollections } from "../../../src/api/collections";
import { useMostPopular } from "../../../src/hooks/usePopular";
import { buildHomeSections, placedPluginIds, resolveMaxItems, type HomeSection } from "../../../src/lib/homeSections";
import { feedItemsToCards, pluginFillsSlot, serverImageUri } from "@evey/client";
import { useRefetchOnReturn } from "@evey/client/native/useRefetchOnReturn";
import { useMediaPrefetch } from "../../../src/hooks/useMediaPrefetch";
import { libraryFirstPageQueries } from "../../../src/lib/libraryGrid";
import { useAfterFirstPaint } from "../../../src/hooks/useAfterFirstPaint";
import { HOME_LISTS_MAX_AGE_MS, refreshHomeLists } from "../../../src/lib/homeFreshness";
import { FOCUS_ROW_PADDED, focusRowPaddedContent } from "../../../src/lib/focusRow";

// How long the home waits for its slower rows before showing what it has.
const HOME_REVEAL_CAP_MS = 2500;
// Side gutter of a row: the first poster's focus ring and scale need room at
// the left edge, not a card flush with the title (owner).
const HOME_ROW_GUTTER = 32;
const HOME_ROW_CONTENT = focusRowPaddedContent(HOME_ROW_GUTTER);
const HOME_TILES_CONTENT = { ...HOME_ROW_CONTENT, gap: GRID_GAP };
const CARD_WIDTH = CARD_WIDTH_FEATURED;
const CARD_HEIGHT = CARD_WIDTH * POSTER_RATIO;
const CARD_TOTAL_WIDTH = CARD_WIDTH + GRID_GAP; // card + separator

// Same reasoning as the media page: the TV renders at 1080p, so a backdrop
// backdrop is requested at screen width instead of the full original.

const tvRowGetItemLayout = (_: unknown, index: number) => ({
  length: CARD_TOTAL_WIDTH,
  offset: CARD_TOTAL_WIDTH * index,
  index,
});

function tvRowKeyExtractor(item: V1MediaItem) {
  return item.id ?? "";
}

function RowSeparator() {
  return <View style={{ width: 16 }} />;
}

// A row whose fetch failed used to return null - identical to a row with no
// items, so a library or a feed that is unreachable read as "empty" rather
// than "the server did not answer" (mobile's LoadFailed, ported here inline
// since a TV row lives inside a vertical scroll, not its own screen).
function RowFailure({ onRetry }: { onRetry?: () => void }) {
  const theme = useTheme();
  const { t } = useTranslation();
  return (
    <View style={styles.rowFailure}>
      <Text style={[styles.rowFailureMessage, { color: theme.colors.textMuted }]}>
        {t("common.loadError")}
      </Text>
      {onRetry ? (
        <FocusableCard
          onPress={onRetry}
          accessibilityLabel={t("common.retry")}
          style={[styles.rowRetryBtn, { backgroundColor: theme.colors.surface }]}
        >
          <Text style={{ color: theme.colors.accent, fontWeight: "600" }}>{t("common.retry")}</Text>
        </FocusableCard>
      ) : null}
    </View>
  );
}

// The home screen must hand the TV remote's initial focus to exactly one
// element: the first row that actually has items, in on-screen order, so the
// remote is never left with nowhere to go. It used to be the hero's Play
// button; the hero is gone (owner's call - five recently-added
// titles sat above the plugin sections, outside the customisation the rest
// of the home obeys), so the focus opens on real content.
export function selectHomeFocusTarget(rowHasItems: boolean[]): number | null {
  const idx = rowHasItems.findIndex(Boolean);
  return idx === -1 ? null : idx;
}

// Where the home stands while the focus sits on its first row: as high as
// it goes (0) while that row still fits whole on screen, else just low enough
// for the row's bottom, posters included, to show. The row's box carries the
// empty margin under it: that margin need not show, the posters do. Unknown
// sizes keep 0.
export function homeTopOffset(row: { y: number; height: number } | undefined, viewportHeight: number): number {
  if (!row || viewportHeight <= 0) return 0;
  const shownBottom = row.y + row.height - ROW_TRAILING_MARGIN + FIRST_ROW_BOTTOM_ROOM;
  return Math.max(0, Math.ceil(shownBottom - viewportHeight));
}

function MediaCardImpl({
  item,
  index,
  serverUrl,
  authHeaders,
  isFirst,
  watchPercent,
  onFocusAt,
  imagePriority,
}: {
  item: V1MediaItem;
  /** The card's place in its row, handed back to onFocusAt. */
  index: number;
  serverUrl: string;
  authHeaders?: { Authorization: string };
  isFirst?: boolean;
  watchPercent?: number;
  /** Stable across the row's renders: an inline closure here defeated the memo. */
  onFocusAt?: (index: number) => void;
  imagePriority?: PosterPriority;
}) {
  const { prefetchOnFocus, cancelPrefetch } = useMediaPrefetch();
  const itemId = item.id;
  const onPress = useCallback(() => router.push(`/media/${itemId}`), [itemId]);
  const onFocus = useCallback(() => {
    onFocusAt?.(index);
    prefetchOnFocus(itemId);
  }, [onFocusAt, index, prefetchOnFocus, itemId]);
  const { t } = useTranslation();
  const theme = useTheme();
  const posterUri = item.id ? artworkUrl(serverUrl, item.id, "poster", artworkPx(CARD_WIDTH), item) : undefined;
  const blurhash = (item.artwork ?? []).find((a) => a.type === "ARTWORK_TYPE_PRIMARY")?.blurhash;
  // A projection without a year (older server, or an item with no release
  // date) would leave MediaCard's subtitle line blank. Falling back to the
  // localized type ("Movie"/"Series") gives the subtitle something to say.
  const typeLabelKey = !item.year ? mediaTypeLabelKey(item.type) : null;

  return (
    <FocusableCard
      onPress={onPress}
      hasTVPreferredFocus={isFirst}
      onFocus={onFocus}
      onBlur={cancelPrefetch}
      accessibilityLabel={displayTitle(item, t)}
      style={styles.card}
    >
      <View style={[styles.poster, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.sm }]}>
        {posterUri ? (
          // The corners are the image's own, not a clipping wrapper's: a
          // rounded overflow-hidden View clips through a path, which the
          // television's GPU pays for on every visible card, every frame.
          <PosterImage
            uri={posterUri}
            headers={authHeaders}
            style={{ width: CARD_WIDTH, height: CARD_HEIGHT, borderRadius: theme.radii.sm }}
            blurhash={blurhash}
            recyclingKey={item.id}
            priority={imagePriority}
          />
        ) : (
          <View style={[styles.posterPlaceholder, { backgroundColor: theme.colors.surface }]}>
            <Text style={{ color: theme.colors.textMuted }}>?</Text>
          </View>
        )}
        <QualityBadges streams={item.streams} />
        <RatingBadge rating={item.communityRating} />
      </View>
      {watchPercent != null && watchPercent > 0 && (
        <View style={[styles.progressBar, { backgroundColor: theme.colors.border }]}>
          <View style={[styles.progressFill, { width: `${watchPercent}%`, backgroundColor: theme.colors.accent }]} />
        </View>
      )}
      <Text style={[styles.cardTitle, { color: theme.colors.text }]} numberOfLines={1}>
        {displayTitle(item, t)}
      </Text>
      {item.year ? (
        <Text style={[styles.cardYear, { color: theme.colors.textMuted }]}>{item.year}</Text>
      ) : typeLabelKey ? (
        <Text style={[styles.cardYear, { color: theme.colors.textMuted }]}>{t(typeLabelKey)}</Text>
      ) : null}
    </FocusableCard>
  );
}

/**
 * A card only re-renders when its own props change. The home rebuilds its
 * rows whenever any of its half-dozen queries answers, and without this every
 * visible card was rebuilt with them - on a screen already found
 * GPU-bound. Every prop must keep its identity for that to hold:
 * a FlatList hands its cells a fresh renderItem on each of its renders, so
 * this memo is the only thing between a home re-render and every visible card.
 */
const MediaCard = memo(MediaCardImpl);

// A row whose content has a page of its own opens it from its title, like the
// web home. The guide spans the row, so up from ANY card lands on the title
// (a bare title is only "above" the cards under it); the cards' own guide
// sends down back to the card left there.
function RowTitle({
  title,
  onOpen,
  onFocus,
  onBlur,
}: {
  title: string;
  onOpen?: () => void;
  onFocus?: () => void;
  onBlur?: () => void;
}) {
  const theme = useTheme();
  if (!onOpen) return <Text style={[styles.rowTitle, { color: theme.colors.text }]}>{title}</Text>;
  return (
    <TVFocusGuideView autoFocus>
      <FocusableCard onPress={onOpen} onFocus={onFocus} onBlur={onBlur} style={styles.rowTitleLink} accessibilityLabel={title}>
        <Text style={[styles.rowTitleText, { color: theme.colors.text }]}>{title}</Text>
        <Ionicons name="chevron-forward" size={22} color={theme.colors.textMuted} />
      </FocusableCard>
    </TVFocusGuideView>
  );
}

function MediaRow({
  title,
  items,
  serverUrl,
  authHeaders,
  watchPercents,
  focusFirst,
  onCardFocus,
  isError,
  onRetry,
  onOpen,
  onEndReached,
  onTitleFocus,
  onTitleBlur,
  imagePriority,
}: {
  title: string;
  /** The row sits below the first screen: its posters queue behind the visible ones. */
  imagePriority?: PosterPriority;
  /** The page this row previews; its title opens it. */
  onOpen?: () => void;
  items: V1MediaItem[];
  serverUrl: string;
  authHeaders?: { Authorization: string };
  watchPercents?: Record<string, number>;
  focusFirst?: boolean;
  /** Fired when any card of this row takes the focus. */
  onCardFocus?: () => void;
  /** The fetch behind this row failed - render the failure block instead of
   * silently disappearing (a failed shelf used to look identical to an
   * empty one). */
  isError?: boolean;
  onRetry?: () => void;
  /** The focus is nearing the row's last cards: time to fetch the next ones. */
  onEndReached?: () => void;
  /** The remote rests on the row's title: the page it opens can be fetched ahead. */
  onTitleFocus?: () => void;
  onTitleBlur?: () => void;
}) {
  // Stable, so the list does not rebuild every visible card whenever this
  // screen re-renders - which it does on each of its half-dozen queries.
  // The next page is asked for when the focus comes within a few cards of
  // the row's end - the list's own onEndReached fired on its first render,
  // since a first page barely overflows the screen.
  // The callers pass onEndReached and onCardFocus as fresh closures on each
  // render: read through a ref, so the cards' focus handler keeps one identity
  // and a re-render of the home does not re-render every card of the row.
  const latest = useRef({ onCardFocus, onEndReached, itemCount: items.length });
  latest.current = { onCardFocus, onEndReached, itemCount: items.length };
  const onFocusAt = useCallback((index: number) => {
    const { onCardFocus: focus, onEndReached: end, itemCount } = latest.current;
    focus?.();
    if (end && index >= itemCount - ROW_END_AHEAD) end();
  }, []);
  const renderCard = useCallback(
    ({ item, index }: { item: V1MediaItem; index: number }) => (
      <MediaCard
        item={item}
        index={index}
        serverUrl={serverUrl}
        authHeaders={authHeaders}
        isFirst={index === 0 && !!focusFirst}
        onFocusAt={onFocusAt}
        watchPercent={item.id ? watchPercents?.[item.id] : undefined}
        imagePriority={imagePriority}
      />
    ),
    [serverUrl, authHeaders, focusFirst, onFocusAt, watchPercents, imagePriority],
  );
  const titleFocus = useCallback(() => {
    onCardFocus?.();
    onTitleFocus?.();
  }, [onCardFocus, onTitleFocus]);
  if (isError) {
    return (
      <View style={styles.rowContainer}>
        <RowTitle title={title} onOpen={onOpen} onFocus={titleFocus} onBlur={onTitleBlur} />
        <RowFailure onRetry={onRetry} />
      </View>
    );
  }
  if (items.length === 0) return null;

  return (
    <View style={styles.rowContainer}>
      <RowTitle title={title} onOpen={onOpen} onFocus={titleFocus} onBlur={onTitleBlur} />
      {/* autoFocus: down from the title lands on the card last left here, or
          the first - not on whichever card sits under the title's centre. */}
      <TVFocusGuideView autoFocus>
      <TVFlatList
        horizontal
        data={items}
        keyExtractor={tvRowKeyExtractor}
        renderItem={renderCard}
        showsHorizontalScrollIndicator={false}
        style={FOCUS_ROW_PADDED}
        contentContainerStyle={HOME_ROW_CONTENT}
        ItemSeparatorComponent={RowSeparator}
        getItemLayout={tvRowGetItemLayout}
        initialNumToRender={5}
        maxToRenderPerBatch={8}
        windowSize={5}
        // Off-screen cards of a row release their native views: a home of
        // eight rows holds a hundred and sixty otherwise.
        removeClippedSubviews
      />
      </TVFocusGuideView>
    </View>
  );
}

// A library row asks for what the screen shows first, then a page more each
// time the focus nears its end, up to the row's budget: twenty full items per
// row, every row at once, was the home's opening cost on a modest set.
const HOME_ROW_FIRST_PAGE = 8;
const HOME_ROW_NEXT_PAGE = 8;
// How many cards before a row's end the focus asks for its next page.
const ROW_END_AHEAD = 3;
// Rows fetched with the top of the home; the others once it has loaded.
const HOME_EAGER_ROWS = 2;
// Sections rendered with the reveal; the rest follow a frame later.
const HOME_FIRST_SECTIONS = 3;
// Room kept under the focused first row when the page scrolls to show it
// whole: the focused card grows a little past its box.
const FIRST_ROW_BOTTOM_ROOM = 24;
// The space under each home row, inside the box the page measures.
const ROW_TRAILING_MARGIN = 32;
// A feed row's size when the admin set none (and its request size, at least).
const HOME_ROW_DEFAULT_SIZE = 20;

type LibrarySection = Extract<HomeSection, { kind: "library" }>;

function libraryRowParams(row: LibrarySection, pageSize: number): LibraryServiceListMediaItemsParams {
  return {
    libraryId: row.libraryId,
    ...(row.libraryType === "LIBRARY_TYPE_SHOWS" ? { type: "MEDIA_ITEM_TYPE_SERIES" as never } : {}),
    ...(row.libraryType === "LIBRARY_TYPE_MOVIES" ? { type: "MEDIA_ITEM_TYPE_MOVIE" as never } : {}),
    sortField: "MEDIA_SORT_FIELD_DATE_ADDED",
    sortOrder: "SORT_ORDER_DESC",
    "pagination.pageSize": pageSize,
    // A title this profile has watched leaves the row, as on web and mobile.
    unwatchedOnly: true,
  };
}

function LibraryMediaRow({
  row,
  firstPage,
  ...rowProps
}: { row: LibrarySection; firstPage: V1ListMediaItemsResponse | undefined } & Omit<
  Parameters<typeof MediaRow>[0],
  "items" | "onEndReached"
>) {
  const params = useMemo(() => libraryRowParams(row, HOME_ROW_NEXT_PAGE), [row]);
  const { items, loadMore } = useRowPages(
    params,
    firstPage,
    HOME_ROW_NEXT_PAGE,
    resolveMaxItems(row.maxItems, HOME_LIBRARY_ROW_PAGE_SIZE),
  );
  // The grid behind the title, fetched while the remote rests on it: measured
  // on a modest set, the grid opened on its requests otherwise.
  const { prefetchQueriesOnFocus, cancelPrefetch } = useMediaPrefetch();
  const onTitleFocus = useCallback(
    () => prefetchQueriesOnFocus(libraryFirstPageQueries(row.libraryId, row.libraryType)),
    [prefetchQueriesOnFocus, row.libraryId, row.libraryType],
  );
  return <MediaRow {...rowProps} items={items} onEndReached={loadMore} onTitleFocus={onTitleFocus} onTitleBlur={cancelPrefetch} />;
}

// The pixel width a tile's art is asked at.
const TILE_PX = artworkPx(CARD_WIDTH);

// A server path gets the server's resize (`?w=`), the same the music screens
// ask for: a home tile pulled the full cover otherwise. An absolute url is a
// third party's, with no resizer, and is left as is.
export function sizedServerPath(url: string | undefined, px: number): string | undefined {
  if (!url || /^https?:/i.test(url)) return url;
  return `${url}${url.includes("?") ? "&" : "?"}w=${Math.round(px)}`;
}

// One tile of a TileRow. Memoised on plain values: the home rebuilds its tile
// lists on each of its renders, and the tiles were re-rendered with them.
const HomeTile = memo(function HomeTile({
  label,
  sublabel,
  uri,
  href,
  a11yLabel,
  height,
  isFirst,
  onFocus,
}: {
  label: string;
  sublabel?: string;
  uri?: string;
  href: string;
  a11yLabel?: string;
  height: number;
  isFirst: boolean;
  onFocus?: () => void;
}) {
  const theme = useTheme();
  const onPress = useCallback(() => router.push(href as never), [href]);
  return (
    <FocusableCard
      onPress={onPress}
      hasTVPreferredFocus={isFirst}
      onFocus={onFocus}
      style={styles.card}
      accessibilityLabel={a11yLabel ?? label}
    >
      <View
        style={{
          width: CARD_WIDTH,
          height,
          borderRadius: theme.radii.sm,
          overflow: "hidden",
          backgroundColor: theme.colors.surface,
          justifyContent: "center",
          alignItems: "center",
        }}
      >
        {uri ? (
          <Image
            cachePolicy="memory-disk"
            source={{ uri }}
            style={{ width: CARD_WIDTH, height }}
            contentFit="cover"
            recyclingKey={href}
          />
        ) : (
          // No artwork: an empty grey square used to be the tile. The
          // first letter at least tells a scanning eye what it is
          // looking at until art arrives.
          <Text style={[styles.tileInitial, { color: theme.colors.textMuted }]}>
            {label.trim().charAt(0).toUpperCase() || "?"}
          </Text>
        )}
      </View>
      <Text style={[styles.cardTitle, { color: theme.colors.text }]} numberOfLines={1}>{label}</Text>
      {sublabel ? (
        <Text style={[styles.cardYear, { color: theme.colors.textMuted }]} numberOfLines={1}>{sublabel}</Text>
      ) : null}
    </FocusableCard>
  );
});

// A generic horizontal row of square-art cards (collections, music albums,
// photo albums). Deliberately separate from MediaRow: those destinations are
// not /media/<id>, and a card that lands the viewer on a screen built for
// something else is the exact mistake the library-row type filter exists to
// prevent.
function TileRow({
  title,
  tiles,
  focusFirst,
  onCardFocus,
  aspectRatio = "square",
  isError,
  onRetry,
  onOpen,
}: {
  title: string;
  /** The page this row previews; its title opens it. */
  onOpen?: () => void;
  tiles: {
    key: string;
    label: string;
    sublabel?: string;
    uri?: string;
    /** Where the tile leads: a string, not a closure, so the tile's memo holds. */
    href: string;
    /** Announced instead of `label` when the visible text is abbreviated - a
     * photo album shows "Holiday" but is called "2024/Holiday", and at three
     * metres the reader is the only thing carrying that context. */
    a11yLabel?: string;
  }[];
  focusFirst?: boolean;
  onCardFocus?: () => void;
  /** "poster" crops to a 2:3 sheet (collections), "square" keeps the tile
   * square (music/photo art, which is actually square). A collection poster
   * forced into a square used to get cropped down to its middle third. */
  aspectRatio?: "poster" | "square";
  isError?: boolean;
  onRetry?: () => void;
}) {
  if (isError) {
    return (
      <View style={styles.rowContainer}>
        <RowTitle title={title} onOpen={onOpen} onFocus={onCardFocus} />
        <RowFailure onRetry={onRetry} />
      </View>
    );
  }
  if (tiles.length === 0) return null;
  const tileHeight = aspectRatio === "poster" ? CARD_HEIGHT : CARD_WIDTH;
  return (
    <View style={styles.rowContainer}>
      <RowTitle title={title} onOpen={onOpen} onFocus={onCardFocus} />
      <TVFocusGuideView autoFocus>
      <TVScrollView horizontal showsHorizontalScrollIndicator={false} style={FOCUS_ROW_PADDED} contentContainerStyle={HOME_TILES_CONTENT}>
        {tiles.map((tile, i) => (
          <HomeTile
            key={tile.key}
            label={tile.label}
            sublabel={tile.sublabel}
            uri={tile.uri}
            href={tile.href}
            a11yLabel={tile.a11yLabel}
            height={tileHeight}
            isFirst={i === 0 && !!focusFirst}
            onFocus={onCardFocus}
          />
        ))}
      </TVScrollView>
      </TVFocusGuideView>
    </View>
  );
}

export default function HomeScreen() {
  const theme = useTheme();
  const { t } = useTranslation();
  const serverUrl = useServerUrl();
  const authHeaders = useAuthHeaders();
  const profileId = useAuthStore((s) => s.profileId) ?? "";
  const accessToken = useAuthStore((s) => s.accessToken);


  // The row plan comes from the server, exactly as on web and mobile: same
  // feed types, same order, same per-section item counts. The TV used to
  // hardcode three rows plus one per library, so an admin who reordered the
  // home changed nothing on the television.
  const feedConfig = useFeedServiceGetFeedConfig({ profileId });
  const feedConfigData = feedConfig.data;
  const libraries = useLibraryServiceListLibraries();
  const sections = useMemo(
    () => buildHomeSections(feedConfigData?.configs ?? [], libraries.data?.libraries ?? []),
    [feedConfigData, libraries.data],
  );
  // ?customize=1 - the Settings entry opens the home with its panel already
  // up, so "reorganise my home" is reachable from where a viewer looks for
  // settings, not only from the home itself.
  const { customize: customizeParam } = useLocalSearchParams<{ customize?: string }>();
  const [customizeOpen, setCustomizeOpen] = useState(customizeParam === "1");
  const demo = useDemoStore((st) => st.demoMode);
  useEffect(() => {
    if (customizeParam === "1") setCustomizeOpen(true);
  }, [customizeParam]);
  // The header's Customize button (tabs layout) reaches the panel this way:
  // the header is drawn by the shell, above this screen.
  useEffect(() => {
    const sub = DeviceEventEmitter.addListener("eveyHomeCustomize", () => setCustomizeOpen(true));
    return () => sub.remove();
  }, []);

  // Display names for the customize panel. Without them a library row reads as
  // a raw UUID and a plugin row as `plg-…`, which is unusable at three metres.
  const libraryNames = useMemo(() => {
    const map: Record<string, string> = {};
    for (const lib of libraries.data?.libraries ?? []) {
      if (lib.id && lib.name) map[lib.id] = lib.name;
    }
    return map;
  }, [libraries.data]);

  // Only plugins shipping a `home.section` module can appear in the feed; the
  // rest must not be offered as rows. Same query and same filter as mobile.
  const { data: pluginsData } = useQuery<{ plugins?: { id?: string; name?: string; frontend?: { slot?: string }[]; sdui?: { slot?: string }[] }[] }>({
    queryKey: ["/api/v1/plugins"],
    queryFn: () => eveyFetch({ url: "/api/v1/plugins", method: "GET" }),
    staleTime: 60_000,
  });
  const pluginNames = useMemo(() => {
    const map: Record<string, string> = {};
    for (const p of pluginsData?.plugins ?? []) {
      if (!p.id || !p.name) continue;
      if (!pluginFillsSlot(p, "home.section")) continue;
      map[p.id] = p.name;
    }
    return map;
  }, [pluginsData]);

  const maxItemsByType = useMemo(() => {
    const map: Record<string, number> = {};
    for (const s of sections) {
      if (s.kind === "feed" && s.maxItems && s.maxItems > 0) map[s.feedType] = s.maxItems;
    }
    return map;
  }, [sections]);

  // The feed config (row sizes, library rows) answers after these requests go
  // out: sized from it, every row was fetched twice while the home opened. A
  // row is asked for what the screen shows; a larger configured size is fetched
  // once the focus nears its end (a limit, not a cursor), the shown items staying put.
  const layoutReady = (feedConfig.isFetched || feedConfig.isError) && (libraries.isFetched || libraries.isError);
  const rowSize = (feedType: string) => resolveMaxItems(maxItemsByType[feedType], HOME_ROW_DEFAULT_SIZE);
  const [grownRows, setGrownRows] = useState<ReadonlySet<string>>(() => new Set());
  const growRow = useCallback(
    (feedType: string) => setGrownRows((prev) => (prev.has(feedType) ? prev : new Set(prev).add(feedType))),
    [],
  );
  const fetchSize = (feedType: string) =>
    grownRows.has(feedType) ? rowSize(feedType) : Math.min(HOME_ROW_DEFAULT_SIZE, rowSize(feedType));
  const keepRow = { query: { placeholderData: keepPreviousData } };
  const resume = usePlaybackServiceGetResumeItems({ limit: fetchSize("resume_playback") }, keepRow);
  // The home tab is never unmounted and its rows stay fresh for minutes: back
  // from the player, a library or anywhere else, the resume row must be re-read
  // or a title started elsewhere (a library, a search) is missing from it.
  useRefetchOnReturn(resume.refetch);
  // New titles reach the rows two ways (see homeFreshness): back on the home,
  // rows older than a minute are read again along with the notification
  // count; and a count that rises - the "new film" notification - re-reads
  // every row at once, the viewer may well still be sitting on the home.
  const qc = useQueryClient();
  const refreshOnReturn = useCallback(() => {
    void refreshHomeLists(qc, HOME_LISTS_MAX_AGE_MS);
    void qc.invalidateQueries({ queryKey: getNotificationServiceGetUnreadCountQueryKey() });
  }, [qc]);
  useRefetchOnReturn(refreshOnReturn);
  // Read once a minute while the home is on screen: the television can sit
  // here all evening, and nothing else would ask.
  const { data: unread } = useNotificationServiceGetUnreadCount(undefined, { query: { refetchInterval: 60_000 } });
  const unreadCount = Number(unread?.count ?? 0);
  const lastUnreadRef = useRef<number | null>(null);
  useEffect(() => {
    const prev = lastUnreadRef.current;
    lastUnreadRef.current = unreadCount;
    if (prev !== null && unreadCount > prev) void refreshHomeLists(qc);
  }, [unreadCount, qc]);
  const recommended = useFeedServiceRecommended({ limit: fetchSize("recommended") }, keepRow);
  const popular = useMostPopular(fetchSize("most_popular"));
  const [resumeSize, recommendedSize, popularSize] = [
    rowSize("resume_playback"),
    rowSize("recommended"),
    rowSize("most_popular"),
  ];
  const resumeItems = useMemo(() => (resume.data?.items ?? []).slice(0, resumeSize), [resume.data, resumeSize]);
  const collections = useCollections();
  // The "recently added" shelf is the per-library
  // rows' job, which is why no client renders it as its own section.
  // Only says whether the server holds anything at all (the empty state):
  // one item answers that, and the screen no longer waits on twenty full ones.
  const recentlyAdded = useLibraryServiceListMediaItems({
    sortField: "MEDIA_SORT_FIELD_DATE_ADDED",
    sortOrder: "SORT_ORDER_DESC",
    "pagination.pageSize": 1,
  });
  const isTopLoading = !layoutReady || resume.isLoading || recentlyAdded.isLoading;

  // Every library row is fetched HERE rather than inside its component, so the
  // screen knows which rows have items - that is what lets the remote's
  // initial focus land on the first row that is actually there.
  const librarySections = useMemo(() => sections.filter((s) => s.kind === "library"), [sections]);
  // The top of the home first: the rows past the second wait until it has
  // loaded, so their payloads are not parsed on the JS thread while the
  // screen is still trying to show its first rows.
  const libraryRowQueries = useQueries({
    queries: librarySections.map((row, i) => {
      const enabled = layoutReady && (i < HOME_EAGER_ROWS || !isTopLoading);
      if (row.libraryType === "LIBRARY_TYPE_MUSIC") {
        return { ...getMusicServiceGetAlbumsQueryOptions({ libraryId: row.libraryId }), enabled };
      }
      if (row.libraryType === "LIBRARY_TYPE_PHOTOS") {
        return { ...getPhotoServiceListPhotoAlbumsQueryOptions({ libraryId: row.libraryId }), enabled };
      }
      return {
        ...getLibraryServiceListMediaItemsQueryOptions(libraryRowParams(row, HOME_ROW_FIRST_PAGE)),
        enabled,
      };
    }),
  });

  // Deliberately NOT waiting on the per-library rows: on the weak-NAS target
  // those are several extra queries, and gating the whole screen on the
  // slowest one turns the home into a long blank spinner. The transverse rows
  // paint as soon as they are ready and library rows fill in behind them.
  // Focus is safe either way: it is claimed by the first row that HAS items
  // at render time, so a row arriving late cannot steal it.
  const isLoading = isTopLoading;
  // The page is REVEALED once, not assembled in front of the viewer: rows
  // that landed one after another, each with its own jank on a television
  // GPU, read as a slow home (owner). The spinner stays until the
  // library rows have answered too - or until a short cap, so a slow NAS
  // still gets a page - and the whole home then fades in together.
  const [revealCapPassed, setRevealCapPassed] = useState(false);
  useEffect(() => {
    const t = setTimeout(() => setRevealCapPassed(true), HOME_REVEAL_CAP_MS);
    return () => clearTimeout(t);
  }, []);
  // Only when BOTH failed. One transverse row erroring still leaves a
  // usable home, and blanking it would be a worse answer than a short page.
  const isError = resume.isError && recentlyAdded.isError;

  const watchPercents = useMemo(() => {
    const map: Record<string, number> = {};
    resume.data?.progress?.forEach((p) => {
      if (p.mediaItemId && p.percentComplete != null) {
        map[p.mediaItemId] = progressPercent(p.percentComplete);
      }
    });
    return map;
  }, [resume.data?.progress]);

  // The recommended feed and the popular endpoint answer with their own
  // shapes; both are projected onto V1MediaItem so one card component serves
  // every row (same projection mobile does).
  const recommendedItems = useMemo(
    () => feedItemsToCards(recommended.data?.items).slice(0, recommendedSize),
    [recommended.data, recommendedSize],
  );
  const popularItems = useMemo(
    () => feedItemsToCards(popular.data).slice(0, popularSize),
    [popular.data, popularSize],
  );

  const recentlyAddedItems = recentlyAdded.data?.items ?? [];
  // Stable identity: a fresh Set every render would make PluginSlot
  // re-evaluate its list on every unrelated re-render of this screen.
  const placedPlugins = useMemo(() => placedPluginIds(feedConfigData?.configs ?? []), [feedConfigData]);
  const tokenParam = accessToken ? `?token=${encodeURIComponent(accessToken)}` : "";

  // Item counts per section, in render order, so selectHomeFocusTarget can
  // hand the remote to the first row that has something in it.
  let libraryCursor = 0;
  const sectionCounts = sections.map((section) => {
    switch (section.kind) {
      case "feed":
        switch (section.feedType) {
          case "resume_playback":
          case "continue_watching":
            return resumeItems.length;
          case "collections":
            return collections.data?.collections?.length ?? 0;
          case "recommended":
            return recommendedItems.length;
          case "most_popular":
            return popularItems.length;
          default:
            return 0;
        }
      case "library": {
        const q = libraryRowQueries[libraryCursor++]?.data as
          | { items?: unknown[]; albums?: unknown[] }
          | undefined;
        return (q?.items ?? q?.albums ?? []).length;
      }
      // A plugin slot owns its own focus and its own emptiness; it never
      // claims the screen's initial focus.
      default:
        return 0;
    }
  });
  const focusTarget = selectHomeFocusTarget(sectionCounts.map((n) => n > 0));

  // The first row claims the focus at mount so the D-pad has somewhere to go,
  // and Android scrolls a newly focused child into view - which pushed the
  // Customize row and the top of the widget off the screen, clipped mid-glyph.
  // Snap back once that settles: focus stays where it is, and the page opens
  // as high as it can while the focused row stays whole on screen. That is
  // its first pixel with one widget above the row; with two, the page scrolls
  // just enough for the row's posters to show entirely.
  // Android scrolls on requestChildFocus, and the row claims focus some frames
  // after mount - a single snap races it and loses. Same remedy the plugin
  // bridge uses for its own late measurements: nudge a few times across the
  // window where the focus settles, then stop.
  const scrollRef = useRef<ScrollViewInstance>(null);
  const viewportHeight = useRef(0);
  const sectionFrames = useRef<Record<number, { y: number; height: number }>>({});
  const focusTargetRef = useRef(focusTarget);
  focusTargetRef.current = focusTarget;
  const topOffset = useCallback(() => {
    const frame = focusTargetRef.current === null ? undefined : sectionFrames.current[focusTargetRef.current];
    return homeTopOffset(frame, viewportHeight.current);
  }, []);
  const scrollToTop = useCallback(() => {
    scrollRef.current?.scrollTo({ y: topOffset(), animated: false });
  }, [topOffset]);
  useEffect(() => {
    const ids = [0, 150, 400].map((d) => setTimeout(scrollToTop, d));
    return () => ids.forEach(clearTimeout);
  }, [focusTarget, scrollToTop]);
  // The first row is the top of the page: while the focus sits on it (or on
  // Customize), the page shows that top, whatever Android did to bring the
  // focused card into view or however the plugin slots above it grew. The
  // snap is driven by FOCUS and by content growth, never by the scroll event
  // itself: undoing scrolls as they happened raced the focus leaving the row,
  // and a DOWN press landed on a second row the page had just hidden again.
  const onFirstRow = useRef(true);
  const snapTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const snapTop = useCallback(() => {
    onFirstRow.current = true;
    scrollToTop();
    // Android scrolls the focused child into view on the layout pass that
    // follows the focus; one more snap after it, unless the focus moved on.
    if (snapTimer.current) clearTimeout(snapTimer.current);
    snapTimer.current = setTimeout(() => {
      snapTimer.current = null;
      if (onFirstRow.current) scrollToTop();
    }, 150);
  }, [scrollToTop]);
  useEffect(() => () => { if (snapTimer.current) clearTimeout(snapTimer.current); }, []);
  const leaveTop = useCallback(() => {
    onFirstRow.current = false;
  }, []);
  const revealBelowTop = useCallback(() => !onFirstRow.current, []);
  const holdTopOnGrowth = useCallback(() => {
    if (onFirstRow.current) scrollToTop();
  }, [scrollToTop]);

  // "Nothing loaded, nothing errored, nothing has an item" used to render as
  // a near-blank screen with just the Customize row - indistinguishable from
  // a broken page. Any row still loading or erroring is excluded: those cases
  // already have their own thing to say (a spinner or RowFailure), and are
  // not "the library is empty".
  const transverseRowsPending = recommended.isLoading || popular.isLoading || collections.isLoading;
  const transverseRowsErrored =
    resume.isError || collections.isError || recommended.isError || popular.isError;
  const libraryRowsUnsettled = libraryRowQueries.some(
    (q) => (q as { isLoading?: boolean; isError?: boolean }).isLoading || (q as { isLoading?: boolean; isError?: boolean }).isError,
  );
  const isAllEmpty =
    !transverseRowsPending &&
    !transverseRowsErrored &&
    !libraryRowsUnsettled &&
    recentlyAddedItems.length === 0 &&
    sectionCounts.every((n) => n === 0);

  function renderSection(section: HomeSection, index: number, libraryIndex: number) {
    const focusFirst = focusTarget === index;
    const imagePriority: PosterPriority = index < HOME_FIRST_SECTIONS ? "normal" : "low";
    const onCardFocus = focusFirst ? snapTop : leaveTop;
    if (section.kind === "plugin") {
      return <PluginSlot key={section.key} name="home.section" pluginId={section.pluginId} />;
    }
    if (section.kind === "library") {
      const data = libraryRowQueries[libraryIndex]?.data as
        | { items?: V1MediaItem[]; albums?: Record<string, unknown>[] }
        | undefined;
      if (section.libraryType === "LIBRARY_TYPE_MUSIC") {
        const albums = (data?.albums ?? []).slice(0, resolveMaxItems(section.maxItems, 20));
        return (
          <TileRow
            key={section.key}
            title={section.name}
            focusFirst={focusFirst}
            onCardFocus={onCardFocus}
            onOpen={() => router.push("/(auth)/(tabs)/music")}
            tiles={albums.map((a) => ({
              key: String(a.id ?? a.title ?? ""),
              label: String(a.title ?? ""),
              sublabel: a.artist ? String(a.artist) : undefined,
              uri: serverImageUri(serverUrl, sizedServerPath(a.coverArtUrl ? String(a.coverArtUrl) : undefined, TILE_PX), tokenParam),
              // Through the shared helper: the album screen needs the library
              // id too, and a bare id left it with a disabled query - a title
              // that was the raw id and "no track found" (device).
              href: musicAlbumHref(String(a.id ?? ""), section.libraryId),
            }))}
          />
        );
      }
      if (section.libraryType === "LIBRARY_TYPE_PHOTOS") {
        const albums = (data?.albums ?? []).slice(0, resolveMaxItems(section.maxItems, 20));
        return (
          <TileRow
            key={section.key}
            title={section.name}
            focusFirst={focusFirst}
            onCardFocus={onCardFocus}
            onOpen={() => router.push("/(auth)/photos")}
            tiles={albums.map((a) => ({
              key: String(a.name ?? ""),
              label: String(a.name ?? "").split("/").pop() ?? "",
              a11yLabel: String(a.name ?? ""),
              sublabel: t("media.photos.photoCount", { count: Number(a.photoCount ?? 0) }),
              uri: a.coverPhotoId
                ? `${serverUrl}/api/v1/photos/${String(a.coverPhotoId)}/serve${tokenParam}&w=400&fmt=webp`
                : undefined,
              href: "/(auth)/photos",
            }))}
          />
        );
      }
      return (
        <LibraryMediaRow
          key={section.key}
          row={section}
          firstPage={data as V1ListMediaItemsResponse | undefined}
          title={t("media.home.recentlyAddedInLibrary", { name: section.name })}
          onOpen={() => router.push(`/library/${section.libraryId}`)}
          serverUrl={serverUrl}
          authHeaders={authHeaders}
          focusFirst={focusFirst}
          imagePriority={imagePriority}
          onCardFocus={onCardFocus}
        />
      );
    }

    switch (section.feedType) {
      case "resume_playback":
      case "continue_watching":
        return (
          <MediaRow
            key={section.key}
            title={t("media.home.continueWatching")}
            items={resumeItems}
            onEndReached={() => resumeItems.length >= fetchSize("resume_playback") && growRow("resume_playback")}
            serverUrl={serverUrl}
            authHeaders={authHeaders}
            watchPercents={watchPercents}
            focusFirst={focusFirst}
            imagePriority={imagePriority}
            onCardFocus={onCardFocus}
            isError={resume.isError}
            onRetry={() => void resume.refetch()}
          />
        );
      case "collections": {
        const all = collections.data?.collections ?? [];
        // 105 repaired sagas landed today: an unbounded row would mount them all.
        const cols = all.slice(0, resolveMaxItems(section.maxItems, 20));
        return (
          <TileRow
            key={section.key}
            title={t("media.home.collections")}
            onOpen={() => router.push("/(auth)/collections")}
            focusFirst={focusFirst}
            onCardFocus={onCardFocus}
            aspectRatio="poster"
            isError={collections.isError}
            onRetry={() => void collections.refetch()}
            tiles={cols.map((c) => ({
              key: c.id,
              label: c.name,
              // A collection poster is usually a TMDB url: no token for it.
              uri: serverImageUri(serverUrl, c.posterUrl, tokenParam),
              href: `/(auth)/collections/${c.id}`,
            }))}
          />
        );
      }
      case "recommended":
        return (
          <MediaRow
            key={section.key}
            title={t("media.home.recommendedForYou")}
            items={recommendedItems}
            onEndReached={() => recommendedItems.length >= fetchSize("recommended") && growRow("recommended")}
            serverUrl={serverUrl}
            authHeaders={authHeaders}
            focusFirst={focusFirst}
            imagePriority={imagePriority}
            onCardFocus={onCardFocus}
            isError={recommended.isError}
            onRetry={() => void recommended.refetch()}
          />
        );
      case "most_popular":
        return (
          <MediaRow
            key={section.key}
            title={t("media.home.mostPopular")}
            items={popularItems}
            serverUrl={serverUrl}
            authHeaders={authHeaders}
            focusFirst={focusFirst}
            imagePriority={imagePriority}
            onCardFocus={onCardFocus}
            isError={popular.isError}
            onRetry={() => void popular.refetch()}
          />
        );
      default:
        return null;
    }
  }

  // A home that fetched nothing used to render its empty rows, which reads as
  // "your library is empty" rather than "the server did not answer". The side
  // nav is drawn by the layout, so this keeps every tab reachable.
  // Only the rows on the first screen hold the reveal back: the ones below it
  // fill in out of sight, so the home still appears in one piece.
  const libraryRowsLoading = libraryRowQueries
    .slice(0, HOME_EAGER_ROWS)
    .some((q) => (q as { isLoading?: boolean }).isLoading);
  const revealed = !isLoading && (revealCapPassed || (!transverseRowsPending && !libraryRowsLoading));
  // The sections under the first screen render once it is painted: in the same
  // commit as the reveal, their rows and posters held the first card back by
  // over a second on a modest set.
  const restRendered = useAfterFirstPaint(revealed ? "home" : undefined);
  const revealOpacity = useRef(new Animated.Value(0)).current;
  useEffect(() => {
    if (!revealed) return;
    Animated.timing(revealOpacity, { toValue: 1, duration: 280, useNativeDriver: true }).start();
  }, [revealed, revealOpacity]);
  if (!revealed && !isError) return <HomeSkeleton />;
  if (isError) {
    return (
      <ScreenState
        loading={false}
        error={isError}
        onRetry={() => {
          void resume.refetch();
          void recentlyAdded.refetch();
        }}
      />
    );
  }

  let renderCursor = 0;
  return (
    <Animated.View style={{ flex: 1, opacity: revealOpacity }}>
    <TVScrollView
      ref={scrollRef}
      // The first row is placed by the rule above; every other row shows
      // whole, with room under it.
      revealEnabled={revealBelowTop}
      style={{ flex: 1, backgroundColor: theme.colors.bg }}
      contentContainerStyle={{ paddingTop: 4, paddingBottom: FOCUS_REVEAL_MARGIN }}
      onContentSizeChange={holdTopOnGrowth}
      onLayout={(e) => {
        viewportHeight.current = e.nativeEvent.layout.height;
        holdTopOnGrowth();
      }}
    >
      {/* Plugin sections the feed config does not place yet render first, the
          same as mobile: a home.section plugin is a hero widget, and pushing
          it under every row made the user reorder it by hand. The ones it DOES
          place are rendered inline below, so they are excluded here or they
          would appear twice. */}
      <PluginSlot name="home.section" excludeRegistered={placedPlugins} />
      {sections.map((section, i) => {
        const libraryIndex = section.kind === "library" ? renderCursor++ : -1;
        if (!(i < HOME_FIRST_SECTIONS || restRendered)) return null;
        // Each section in a plain box, so the page knows where the focused
        // row ends (the same box for every kind: a row never remounts when
        // the focus target moves).
        return (
          <View
            key={section.key}
            collapsable={false}
            onLayout={(e) => {
              const { y, height } = e.nativeEvent.layout;
              sectionFrames.current[i] = { y, height };
              if (i === focusTargetRef.current) holdTopOnGrowth();
            }}
          >
            {renderSection(section, i, libraryIndex)}
          </View>
        );
      })}

      {/* Nothing loaded anywhere and nothing errored either: a fresh install
          with no library scanned yet, or every feed disabled. The screen used
          to fall through to just the Customize row, which reads as broken
          rather than as "add a library". This is the only focusable content
          on the page in that case, so it claims the initial focus. */}
      {isAllEmpty ? (
        <View style={styles.emptyStateContainer}>
          <FocusableCard
            hasTVPreferredFocus={focusTarget === null}
            onPress={() => setCustomizeOpen(true)}
            accessibilityLabel={t("media.home.emptyLibrary")}
            style={[styles.emptyStateCard, { backgroundColor: theme.colors.surface }]}
          >
            <Text style={[styles.emptyStateTitle, { color: theme.colors.text }]}>
              {t("media.home.emptyLibrary")}
            </Text>
          </FocusableCard>
        </View>
      ) : null}

      <FeedCustomizePanel
        // The home layout is the shared profile's on the demo: never opened.
        visible={customizeOpen && !demo}
        onClose={() => setCustomizeOpen(false)}
        configs={feedConfigData?.configs ?? []}
        profileId={profileId}
        libraryNames={libraryNames}
        pluginNames={pluginNames}
      />
    </TVScrollView>
    </Animated.View>
  );
}

// What the home is about to be, pulsing, while its rows answer: a widget
// block, a row title, a row of posters, at the sizes the real ones will
// have, so the fade-in lands the content where the eye already is. A
// spinner in the middle of a dark screen read as "nothing is happening"
// (owner).
function HomeSkeleton() {
  const theme = useTheme();
  const { t } = useTranslation();
  const { height: windowHeight } = useWindowDimensions();
  const pulse = useRef(new Animated.Value(0.45)).current;
  useEffect(() => {
    const loop = Animated.loop(
      Animated.sequence([
        Animated.timing(pulse, { toValue: 0.9, duration: 700, useNativeDriver: true }),
        Animated.timing(pulse, { toValue: 0.45, duration: 700, useNativeDriver: true }),
      ]),
    );
    loop.start();
    return () => loop.stop();
  }, [pulse]);
  const block = { backgroundColor: theme.colors.surface, borderRadius: theme.radii.sm };
  return (
    <Animated.View style={{ flex: 1, paddingTop: 4, opacity: pulse }} accessibilityLabel={t("common.loading", "Loading")}>
      <View style={[block, { height: homeWidgetBudget(windowHeight), marginHorizontal: 24, borderRadius: theme.radii.md }]} />
      <View style={[block, { height: 26, width: 280, marginLeft: HOME_ROW_GUTTER, marginTop: 28, marginBottom: 14 }]} />
      <View style={{ flexDirection: "row", paddingLeft: HOME_ROW_GUTTER, gap: GRID_GAP, overflow: "hidden" }}>
        {Array.from({ length: 8 }, (_, i) => (
          <View key={i}>
            <View style={[block, { width: CARD_WIDTH, height: CARD_HEIGHT }]} />
            <View style={[block, { height: 16, width: CARD_WIDTH * 0.8, marginTop: 10 }]} />
          </View>
        ))}
      </View>
    </Animated.View>
  );
}

const styles = StyleSheet.create({
  rowContainer: {
    marginBottom: ROW_TRAILING_MARGIN,
  },
  rowTitle: {
    fontSize: 24,
    fontWeight: "700",
    paddingHorizontal: HOME_ROW_GUTTER,
    marginBottom: 10,
  },
  // The text stays on the gutter: 3 of focus border + 12 of padding.
  rowTitleLink: {
    flexDirection: "row",
    alignItems: "center",
    gap: 6,
    alignSelf: "flex-start",
    marginLeft: HOME_ROW_GUTTER - 15,
    marginBottom: 7,
    paddingHorizontal: 12,
  },
  rowTitleText: {
    fontSize: 24,
    fontWeight: "700",
  },
  rowFailure: {
    paddingHorizontal: 24,
    alignItems: "flex-start",
    gap: 10,
  },
  rowFailureMessage: {
    fontSize: 17,
  },
  rowRetryBtn: {
    paddingVertical: 10,
    paddingHorizontal: 24,
    borderRadius: 8,
  },
  emptyStateContainer: {
    paddingHorizontal: 24,
    marginBottom: 32,
    alignItems: "flex-start",
  },
  emptyStateCard: {
    paddingVertical: 16,
    paddingHorizontal: 32,
    borderRadius: 12,
  },
  emptyStateTitle: {
    fontSize: 20,
    fontWeight: "600",
  },
  card: {
    width: CARD_WIDTH,
  },
  tileInitial: {
    fontSize: 40,
    fontWeight: "700",
  },
  poster: {
    width: CARD_WIDTH,
    height: CARD_HEIGHT,
    overflow: "hidden",
    position: "relative",
  },
  posterPlaceholder: {
    width: CARD_WIDTH,
    height: CARD_HEIGHT,
    justifyContent: "center",
    alignItems: "center",
  },
  progressBar: {
    height: 4,
    borderRadius: 2,
    marginTop: 4,
    overflow: "hidden",
  },
  progressFill: {
    height: "100%",
    borderRadius: 2,
  },
  cardTitle: {
    fontSize: 15,
    fontWeight: "600",
    marginTop: 4,
  },
  cardYear: {
    fontSize: 13,
    marginTop: 2,
  },
});
