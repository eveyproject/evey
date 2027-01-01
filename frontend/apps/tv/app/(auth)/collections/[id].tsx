import { useCallback } from "react";
import { View, Text, StyleSheet } from "react-native";
import { TVFlatList } from "../../../src/components/FocusScroll";
import { useGridColumns, DEEP_SCREEN_GRID_INSET } from "../../../src/hooks/useGridColumns";
import { Image } from "expo-image";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useTranslation } from "react-i18next";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { useCollection, type CollectionItem } from "../../../src/api/collections";
import { FocusableCard } from "../../../src/components/FocusableCard";
import { ScreenState } from "../../../src/components/ScreenState";
import { artworkUrl } from "../../../src/lib/artwork";
import { useServerUrl } from "../../../src/hooks/useServerUrl";
import { useAuthHeaders } from "../../../src/hooks/useAuthenticatedImage";
import { useMediaPrefetch } from "../../../src/hooks/useMediaPrefetch";


function tvColKeyExtractor(item: CollectionItem) {
  return item.id;
}

function TVColSeparator() {
  return <View style={{ height: 16 }} />;
}

const COLLECTION_CARD_WIDTH = 160;

export default function CollectionDetailScreen() {
  const numColumns = useGridColumns(COLLECTION_CARD_WIDTH, DEEP_SCREEN_GRID_INSET);
  const { prefetchOnFocus, cancelPrefetch } = useMediaPrefetch();
  const { id } = useLocalSearchParams<{ id: string }>();
  const theme = useTheme();
  const { t } = useTranslation();
  const router = useRouter();
  const serverUrl = useServerUrl();
  const authHeaders = useAuthHeaders();

  const { data, isLoading, isError, refetch, fetchNextPage, hasNextPage, isFetchingNextPage } = useCollection(id ?? "");
  const col = data?.collection;
  const items = data?.items ?? [];

  const renderItem = useCallback(
    ({ item, index }: { item: CollectionItem; index: number }) => {
      const poster = serverUrl && item.id ? artworkUrl(serverUrl, item.id, "poster", 320) : undefined;
      return (
        <FocusableCard
          onPress={() => router.push(`/media/${item.id}`)}
          onFocus={() => prefetchOnFocus(item.id)}
          onBlur={cancelPrefetch}
          hasTVPreferredFocus={index === 0}
          style={[styles.card, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}
          accessibilityLabel={item.title}
        >
          <View style={[styles.poster, { backgroundColor: theme.colors.surfaceRaised, borderRadius: theme.radii.sm, overflow: "hidden" }]}>
            {poster ? (
              <Image
                source={{ uri: poster, headers: authHeaders }}
                style={StyleSheet.absoluteFill}
                contentFit="cover"
              />
            ) : (
              <Text style={{ color: theme.colors.textMuted, fontSize: 13 }}>{t("common.noPoster")}</Text>
            )}
          </View>
          <Text style={[styles.title, { color: theme.colors.text }]} numberOfLines={2}>
            {item.title}
          </Text>
          {item.year ? (
            <Text style={[styles.year, { color: theme.colors.textMuted }]}>{item.year}</Text>
          ) : null}
        </FocusableCard>
      );
    },
    [theme, router, t, serverUrl, authHeaders, prefetchOnFocus, cancelPrefetch],
  );

  if (isLoading || isError) {
    return <ScreenState loading={isLoading} error={isError} onRetry={() => void refetch()} />;
  }

  return (
    <View style={[styles.container, { backgroundColor: theme.colors.bg }]}>
      <Text style={[styles.header, { color: theme.colors.text }]}>{col?.name ?? t("media.collections.title")}</Text>
      {col?.overview ? (
        <Text style={[styles.overview, { color: theme.colors.textMuted }]} numberOfLines={3}>
          {col.overview}
        </Text>
      ) : null}
      <TVFlatList
        data={items}
        keyExtractor={tvColKeyExtractor}
        renderItem={renderItem}
        key={numColumns}
        numColumns={numColumns}
        contentContainerStyle={{ padding: 24 }}
        ItemSeparatorComponent={TVColSeparator}
        initialNumToRender={10}
        maxToRenderPerBatch={15}
        windowSize={5}
        removeClippedSubviews={true}
        onEndReachedThreshold={0.5}
        onEndReached={() => {
          if (hasNextPage && !isFetchingNextPage) void fetchNextPage();
        }}
        ListEmptyComponent={
          <View style={styles.center}>
            <Text style={{ color: theme.colors.textMuted, fontSize: 20 }}>{t("common.noItems")}</Text>
          </View>
        }
      />
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1 },
  center: { flex: 1, justifyContent: "center", alignItems: "center" },
  header: { fontSize: 30, fontWeight: "700", paddingHorizontal: 24, paddingTop: 32, paddingBottom: 16 },
  overview: { fontSize: 17, paddingHorizontal: 24, marginTop: -8, marginBottom: 16 },
  card: { flex: 1, margin: 8, padding: 12, alignItems: "center" },
  poster: { width: COLLECTION_CARD_WIDTH, height: COLLECTION_CARD_WIDTH * 1.5, justifyContent: "center", alignItems: "center" },
  title: { fontSize: 15, fontWeight: "600", marginTop: 8, textAlign: "center" },
  year: { fontSize: 13, marginTop: 2 },
});
