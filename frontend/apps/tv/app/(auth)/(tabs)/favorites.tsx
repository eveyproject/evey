import { useCallback } from "react";
import { View, Text, StyleSheet } from "react-native";
import { TVFlatList } from "../../../src/components/FocusScroll";
import { useGridColumns, TAB_SCREEN_GRID_INSET } from "../../../src/hooks/useGridColumns";
import { useRouter } from "expo-router";
import { useTranslation } from "react-i18next";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { useFavoritesList, type FavoriteItem } from "../../../src/hooks/useFavorite";
import { useServerUrl } from "../../../src/hooks/useServerUrl";
import { useAuthHeaders } from "../../../src/hooks/useAuthenticatedImage";
import { artworkPx, artworkUrl } from "../../../src/lib/artwork";
import { FocusableCard } from "../../../src/components/FocusableCard";
import { PosterImage } from "../../../src/components/PosterImage";
import { ScreenState } from "../../../src/components/ScreenState";
import { CARD_WIDTH_GRID, POSTER_RATIO, LABEL_BLOCK_HEIGHT, GRID_GAP } from "../../../src/lib/tvLayout";
import { useMediaPrefetch } from "../../../src/hooks/useMediaPrefetch";

const CARD_WIDTH = CARD_WIDTH_GRID;
const POSTER_HEIGHT = CARD_WIDTH * POSTER_RATIO;
const ROW_HEIGHT = POSTER_HEIGHT + LABEL_BLOCK_HEIGHT + GRID_GAP; // poster + text + gap

function tvFavKeyExtractor(item: FavoriteItem) {
  return item.mediaItemId;
}

// With columns, the list indexes its ROWS: the offset is the row's, not the
// card's divided by the column count (every row came out at offset 0).
const tvFavGetItemLayout = (_: unknown, index: number) => ({
  length: ROW_HEIGHT,
  offset: ROW_HEIGHT * index,
  index,
});

export default function FavoritesScreen() {
  const numColumns = useGridColumns(CARD_WIDTH, TAB_SCREEN_GRID_INSET);
  const { prefetchOnFocus, cancelPrefetch } = useMediaPrefetch();
  const theme = useTheme();
  const { t } = useTranslation();
  const router = useRouter();
  const serverUrl = useServerUrl();
  const authHeaders = useAuthHeaders();
  const { data: favorites, isLoading, isError, refetch } = useFavoritesList();

  const renderItem = useCallback(
    ({ item, index }: { item: FavoriteItem; index: number }) => (
      <FocusableCard
        onPress={() => router.push(`/media/${item.mediaItemId}`)}
        onFocus={() => prefetchOnFocus(item.mediaItemId)}
        onBlur={cancelPrefetch}
        hasTVPreferredFocus={index === 0}
        style={styles.gridItem}
        accessibilityLabel={item.title ?? t("common.untitled", "Untitled")}
      >
        <View style={[styles.poster, { borderRadius: theme.radii.sm, backgroundColor: theme.colors.surface, overflow: "hidden" }]}>
          <PosterImage
            uri={artworkUrl(serverUrl, item.mediaItemId, "poster", artworkPx(CARD_WIDTH))}
            headers={authHeaders}
            style={StyleSheet.absoluteFill}
            recyclingKey={item.mediaItemId}
          />
        </View>
        <Text style={[styles.title, { color: theme.colors.text }]} numberOfLines={2}>
          {item.title ?? t("common.untitled", "Untitled")}
        </Text>
        {!!item.year && (
          <Text style={{ color: theme.colors.textMuted, fontSize: 13, textAlign: "center" }}>
            {item.year}
          </Text>
        )}
      </FocusableCard>
    ),
    [theme, router, t, serverUrl, authHeaders, prefetchOnFocus, cancelPrefetch],
  );

  if (isLoading || isError) {
    return <ScreenState loading={isLoading} error={isError} onRetry={() => void refetch()} />;
  }

  return (
    <View style={[styles.container, { backgroundColor: theme.colors.bg }]}>
      <Text style={[styles.header, { color: theme.colors.text }]}>{t("media.favorites.title")}</Text>
      <TVFlatList
        data={favorites ?? []}
        keyExtractor={tvFavKeyExtractor}
        renderItem={renderItem}
        key={numColumns}
        numColumns={numColumns}
        contentContainerStyle={{ padding: 24 }}
        columnWrapperStyle={{ gap: 12, marginBottom: 16 }}
        getItemLayout={tvFavGetItemLayout}
        initialNumToRender={10}
        maxToRenderPerBatch={15}
        windowSize={5}
        removeClippedSubviews={true}
        ListEmptyComponent={
          <View style={styles.center}>
            <Text style={{ color: theme.colors.textMuted, fontSize: 20, marginBottom: 16 }}>{t("media.favorites.empty")}</Text>
            {/* A sentence and nothing else is a dead end: the viewer has to
                guess that the way out is the rail. Same affordance the empty
                collections and playlists screens already offer. */}
            <FocusableCard
              hasTVPreferredFocus
              onPress={() => router.push("/(auth)/(tabs)/library")}
              style={[styles.emptyAction, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}
              accessibilityLabel={t("media.library.libraries")}
            >
              <Text style={{ color: theme.colors.accent, fontSize: 17, fontWeight: "600" }}>{t("media.library.libraries")}</Text>
            </FocusableCard>
          </View>
        }
      />
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1 },
  center: { flex: 1, justifyContent: "center", alignItems: "center" },
  header: { fontSize: 30, fontWeight: "700", paddingHorizontal: 24, paddingTop: 32 },
  emptyAction: { paddingHorizontal: 24, paddingVertical: 10 },
  gridItem: { width: CARD_WIDTH, alignItems: "center" },
  poster: {
    width: CARD_WIDTH,
    height: POSTER_HEIGHT,
    justifyContent: "center",
    alignItems: "center",
  },
  title: { fontSize: 15, fontWeight: "500", marginTop: 8, textAlign: "center" },
});
