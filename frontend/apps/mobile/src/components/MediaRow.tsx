import { memo, useCallback, useMemo } from "react";
import { View, Text, FlatList, StyleSheet, Pressable } from "react-native";
import { useRowCardWidth } from "../lib/rowCardWidth";
import { router } from "expo-router";
import { useTranslation } from "react-i18next";
import type { V1MediaItem } from "@evey/api";
import { useTheme } from "../providers/ThemeProvider";
import { itemShowsWatched, useWatchProgressMaps } from "../hooks/useWatchedMap";
import { MediaCard } from "./MediaCard";
import { RowTitle } from "./RowTitle";
import { FONT_SIZE } from "@evey/theme";

interface MediaRowProps {
  title: string;
  seeAllHref?: string;
  items: V1MediaItem[];
  onItemPress?: (item: V1MediaItem) => void;
  /** Long press on a card: its actions sheet. */
  onItemLongPress?: (item: V1MediaItem) => void;
  watchPercents?: Record<string, number>;
}

export const MediaRow = memo(function MediaRow({ title, seeAllHref, items, onItemPress, onItemLongPress, watchPercents }: MediaRowProps) {
  const theme = useTheme();
  const { t } = useTranslation();
  const { watchedMap } = useWatchProgressMaps();
  const cardWidth = useRowCardWidth();
  const cardStep = cardWidth + theme.spacing.sm;
  const getItemLayout = useCallback((_: unknown, index: number) => ({ length: cardStep, offset: cardStep * index, index }), [cardStep]);

  const titleStyle = useMemo(() => ({ paddingHorizontal: theme.spacing.md }), [theme.spacing.md]);

  const contentStyle = useMemo(
    () => ({ paddingHorizontal: theme.spacing.md }),
    [theme.spacing.md],
  );

  const renderItem = useCallback(
    ({ item }: { item: V1MediaItem }) => (
      <MediaCard
        item={item}
        width={cardWidth}
        onPress={() => onItemPress?.(item)}
        onLongPress={onItemLongPress ? () => onItemLongPress(item) : undefined}
        watchPercent={watchPercents?.[item.id ?? ""]}
        watched={item.id ? itemShowsWatched(item, watchedMap) : false}
      />
    ),
    [onItemPress, onItemLongPress, watchPercents, watchedMap, cardWidth],
  );

  if (!items.length) return null;

  return (
    <View style={{ marginBottom: theme.spacing.lg }}>
      <View style={[styles.rowHeader, { marginBottom: theme.spacing.sm }]}>
        <RowTitle title={title} href={seeAllHref} style={titleStyle} />
        {seeAllHref && (
          <Pressable onPress={() => router.push(seeAllHref as never)} style={[styles.seeAll, { paddingHorizontal: theme.spacing.md }]} accessible={true} accessibilityLabel={t("common.seeAll", "See all")} accessibilityRole="button">
            <Text style={{ color: theme.colors.accent, fontSize: FONT_SIZE.xs }}>{t("common.seeAll", "See all")}</Text>
          </Pressable>
        )}
      </View>
      <FlatList
        horizontal
        data={items}
        keyExtractor={keyExtractor}
        showsHorizontalScrollIndicator={false}
        contentContainerStyle={contentStyle}
        renderItem={renderItem}
        getItemLayout={getItemLayout}
        initialNumToRender={4}
        maxToRenderPerBatch={8}
        windowSize={5}
      />
    </View>
  );
});

function keyExtractor(item: V1MediaItem) {
  return item.id ?? "";
}

const styles = StyleSheet.create({
  // The negative margin keeps the row header as low as its title.
  seeAll: { minHeight: 44, marginVertical: -10, justifyContent: "center" },
  rowHeader: { flexDirection: "row", alignItems: "center", justifyContent: "space-between" },
});
