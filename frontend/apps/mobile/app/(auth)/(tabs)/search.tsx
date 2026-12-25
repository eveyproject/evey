import { useState, useCallback, useRef, useEffect } from "react";
import { displayTitle } from "@evey/api";
import {
  View,
  Text,
  TextInput,
  FlatList,
  TouchableOpacity,
  Pressable,
  ScrollView,
  StyleSheet,
} from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { Image } from "expo-image";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { Skeleton } from "../../../src/components/Skeleton";
import { useRouter, useLocalSearchParams } from "expo-router";
import { useTranslation } from "react-i18next";
import { useLibraryServiceSearchMedia, useMusicServiceSearchMusic } from "@evey/api";
import { useAllGenres } from "../../../src/hooks/useAllGenres";
import type { V1MediaItem, V1Track } from "@evey/api";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { useAuthHeaders } from "../../../src/hooks/useAuthenticatedImage";
import { useServerUrl } from "../../../src/hooks/useServerUrl";
import { useKeyboardHeight } from "../../../src/hooks/useKeyboardHeight";
import { artworkUrl } from "../../../src/lib/artwork";
import { useMusicQueueStore } from "../../../src/stores/musicQueue";
import { ITEM_TYPE_KEYS } from "../../../src/components/SearchDropdown";
import { searchTrackMusicSource } from "../../../src/components/music/musicSource";
import { MAX_SEARCH_HISTORY, pushSearchHistory, removeSearchHistoryEntry } from "../../../src/components/library/searchHistory";
import * as SecureStore from "expo-secure-store";
import { coverArtUri } from "../../../src/lib/coverArtUri";

const HISTORY_KEY = "evey-search-history";

function loadSearchHistory(): string[] {
  try {
    const raw = SecureStore.getItem(HISTORY_KEY);
    return raw ? JSON.parse(raw) : [];
  } catch {
    return [];
  }
}

function saveSearchHistory(history: string[]) {
  try {
    SecureStore.setItem(HISTORY_KEY, JSON.stringify(history.slice(0, MAX_SEARCH_HISTORY)));
  } catch (err) { console.warn("caught", err); }
}

type MediaTypeFilter = "MEDIA_ITEM_TYPE_MOVIE" | "MEDIA_ITEM_TYPE_SERIES";
type SortField = "MEDIA_SORT_FIELD_TITLE" | "MEDIA_SORT_FIELD_YEAR" | "MEDIA_SORT_FIELD_DATE_ADDED";
type SortOrder = "SORT_ORDER_ASC" | "SORT_ORDER_DESC";

function searchKeyExtractor(item: { id?: string }) {
  return item.id ?? "";
}

export default function SearchScreen() {
  const theme = useTheme();
  const router = useRouter();
  const { t } = useTranslation();
  const serverUrl = useServerUrl();
  const params = useLocalSearchParams<{ q?: string; kind?: string }>();
  const insets = useSafeAreaInsets();
  const keyboardHeight = useKeyboardHeight();
  // The header's field is this page's field: it writes the query in the route.
  const query = (typeof params.q === "string" ? params.q : "").trim();
  // Search scope: video catalog (default) or music.
  const routeKind = params.kind === "music" ? "music" : "media";
  const [searchKind, setSearchKind] = useState<"media" | "music">(routeKind);
  useEffect(() => setSearchKind(routeKind), [routeKind, params.q]);
  const setQueue = useMusicQueueStore((s) => s.setQueue);
  const authHeaders = useAuthHeaders();
  const [searchHistory, setSearchHistory] = useState<string[]>(() => loadSearchHistory());
  const lastSubmitted = useRef("");

  const [typeFilter, setTypeFilter] = useState<MediaTypeFilter | undefined>(
    undefined,
  );
  const [genre, setGenre] = useState("");
  const [yearMin, setYearMin] = useState("");
  const [yearMax, setYearMax] = useState("");
  const [showFilters, setShowFilters] = useState(false);
  // Real genres from the user's libraries, not a hardcoded English list: the
  // filter matches the stored genre string exactly, so English chips returned
  // nothing at all on a French library.
  const { data: availableGenres = [] } = useAllGenres(showFilters);
  const [sortField, setSortField] = useState<SortField | undefined>(undefined);
  const [sortOrder, setSortOrder] = useState<SortOrder | undefined>(undefined);

  const sortOptions: Array<{
    label: string;
    field: SortField | undefined;
    order: SortOrder | undefined;
  }> = [
    {
      label: t("media.search.relevance"),
      field: undefined,
      order: undefined,
    },
    {
      label: t("media.search.titleAZ"),
      field: "MEDIA_SORT_FIELD_TITLE",
      order: "SORT_ORDER_ASC",
    },
    {
      label: t("media.search.yearNewest"),
      field: "MEDIA_SORT_FIELD_YEAR",
      order: "SORT_ORDER_DESC",
    },
    {
      label: t("media.search.dateAdded"),
      field: "MEDIA_SORT_FIELD_DATE_ADDED",
      order: "SORT_ORDER_DESC",
    },
  ];

  const addToHistory = useCallback((q: string) => {
    const trimmed = q.trim();
    if (!trimmed || trimmed === lastSubmitted.current) return;
    lastSubmitted.current = trimmed;
    setSearchHistory((prev) => {
      const updated = pushSearchHistory(prev, trimmed);
      saveSearchHistory(updated);
      return updated;
    });
  }, []);

  const clearHistory = useCallback(() => {
    setSearchHistory([]);
    saveSearchHistory([]);
  }, []);

  // Removes a single recent-search entry, mirroring web's per-entry remove
  // button (search.lazy.tsx:354-360) - mobile previously only had "clear all".
  const removeHistoryEntry = useCallback((entry: string) => {
    setSearchHistory((prev) => {
      const updated = removeSearchHistoryEntry(prev, entry);
      saveSearchHistory(updated);
      return updated;
    });
  }, []);

  useEffect(() => {
    if (query.length > 1) addToHistory(query);
  }, [query, addToHistory]);

  const { data, isLoading, isError, refetch } = useLibraryServiceSearchMedia(
    {
      query,
      ...(typeFilter ? { type: typeFilter } : {}),
      ...(genre ? { genre } : {}),
      ...(yearMin ? { yearMin: parseInt(yearMin) } : {}),
      ...(yearMax ? { yearMax: parseInt(yearMax) } : {}),
      ...(sortField ? { sortField, sortOrder } : {}),
      limit: 40,
    },
    { query: { enabled: query.length > 1 && searchKind === "media" } },
  );

  const { data: musicData, isLoading: musicLoading, isError: musicIsError, refetch: refetchMusic } = useMusicServiceSearchMusic(
    { query, limit: 40 },
    { query: { enabled: query.length > 1 && searchKind === "music" } },
  );
  const musicItems = musicData?.tracks ?? [];

  const items = data?.items ?? [];
  const totalHits = data?.totalHits ?? items.length;
  const hasQuery = query.length > 1;
  const count = !hasQuery ? 0 : searchKind === "music" ? musicItems.length : totalHits;

  const playMusicTrack = useCallback((tr: V1Track) => {
    setQueue([{
      id: tr.id ?? "",
      title: tr.title ?? "",
      artist: tr.artist ?? "",
      album: tr.album ?? "",
      duration: tr.duration ?? 0,
    }], 0, searchTrackMusicSource(tr.albumId, tr.album));
  }, [setQueue]);

  const renderMusicItem = useCallback(({ item }: { item: V1Track }) => {
    const cover = coverArtUri(serverUrl, item.coverArtUrl, 48);
    return (
      <TouchableOpacity
        activeOpacity={0.7}
        onPress={() => playMusicTrack(item)}
        style={[styles.row, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}
      >
        <View style={[styles.musicThumb, { borderRadius: theme.radii.sm, backgroundColor: theme.colors.surfaceRaised, justifyContent: "center", alignItems: "center" }]}>
          {cover ? (
            <Image cachePolicy="memory-disk" source={{ uri: cover, headers: authHeaders }} style={{ width: 48, height: 48, borderRadius: theme.radii.sm }} contentFit="cover" transition={150} />
          ) : (
            <Ionicons name="musical-notes" size={20} color={theme.colors.textMuted} />
          )}
        </View>
        <View style={styles.info}>
          <Text style={[styles.title, { color: theme.colors.text }]} numberOfLines={1}>{item.title}</Text>
          <Text style={[styles.meta, { color: theme.colors.textMuted }]} numberOfLines={1}>
            {[item.artist, item.album].filter(Boolean).join(" · ")}
          </Text>
        </View>
        <Ionicons name="play" size={18} color={theme.colors.accent} />
      </TouchableOpacity>
    );
  }, [theme, serverUrl, authHeaders, playMusicTrack]);
  const hasActiveFilters = !!typeFilter || !!genre || !!yearMin || !!yearMax || !!sortField;

  const clearAllFilters = useCallback(() => {
    setTypeFilter(undefined);
    setGenre("");
    setYearMin("");
    setYearMax("");
    setSortField(undefined);
    setSortOrder(undefined);
  }, []);

  const typeFilters: Array<{
    label: string;
    value: MediaTypeFilter | undefined;
  }> = [
    { label: t("media.search.all"), value: undefined },
    { label: t("media.search.movies"), value: "MEDIA_ITEM_TYPE_MOVIE" },
    { label: t("media.search.series"), value: "MEDIA_ITEM_TYPE_SERIES" },
  ];

  const renderItem = useCallback(
    ({ item }: { item: V1MediaItem }) => {
      const poster = serverUrl && item.id ? artworkUrl(serverUrl, item.id, "poster", 200, item) : undefined;
      return (
        <TouchableOpacity
          style={[
            styles.row,
            {
              backgroundColor: theme.colors.surface,
              borderRadius: theme.radii.md,
            },
          ]}
          activeOpacity={0.7}
          onPress={() => router.push(`/media/${item.id}`)}
          accessible={true}
          accessibilityLabel={displayTitle(item, t)}
          accessibilityRole="button"
        >
          {poster ? (
            <Image
              cachePolicy="memory-disk"
              source={{ uri: poster, headers: authHeaders }}
              style={[styles.thumb, { borderRadius: theme.radii.sm }]}
              contentFit="cover"
              transition={200}
            />
          ) : (
            <View
              style={[
                styles.thumb,
                {
                  borderRadius: theme.radii.sm,
                  backgroundColor: theme.colors.surfaceRaised,
                  justifyContent: "center",
                  alignItems: "center",
                },
              ]}
            >
              <Text
                style={{ color: theme.colors.textMuted, fontSize: 10 }}
              >
                ?
              </Text>
            </View>
          )}
          <View style={styles.info}>
            <Text
              style={[styles.title, { color: theme.colors.text }]}
              numberOfLines={1}
            >
              {displayTitle(item, t)}
            </Text>
            <Text style={[styles.meta, { color: theme.colors.textMuted }]}>
              {[item.year, item.type && ITEM_TYPE_KEYS[item.type] ? t(ITEM_TYPE_KEYS[item.type]) : ""].filter(Boolean).join(" · ")}
            </Text>
          </View>
        </TouchableOpacity>
      );
    },
    [theme, router, authHeaders, serverUrl, t],
  );

  // The filters scroll away with the results: fixed above them, they left a
  // landscape phone no room for a single row.
  const header = (
    <View style={{ gap: 8, paddingBottom: 8 }}>
      {hasQuery && (
        <View style={styles.wrap}>
          <Chip label={t("media.search.sectionMedia")} active={searchKind === "media"} onPress={() => setSearchKind("media")} />
          <Chip label={t("media.search.sectionMusic")} active={searchKind === "music"} onPress={() => setSearchKind("music")} />
        </View>
      )}

      {hasQuery && searchKind === "media" && (
        <View style={styles.wrap}>
          {typeFilters.map((f) => (
            <Chip key={f.value ?? "all"} label={f.label} active={typeFilter === f.value} onPress={() => setTypeFilter(f.value)} />
          ))}
          <Chip
            label={t("media.search.filters") + (hasActiveFilters && !showFilters ? " ●" : "")}
            active={showFilters}
            onPress={() => setShowFilters((v) => !v)}
          />
          {hasActiveFilters && <Chip label={t("media.search.clearFilters")} muted onPress={clearAllFilters} />}
        </View>
      )}

      {hasQuery && searchKind === "media" && showFilters && (
        <View style={[styles.filtersPanel, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}>
          <Text style={[styles.filterLabel, { color: theme.colors.textMuted }]}>{t("media.search.genre")}</Text>
          <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.scrollChips} keyboardShouldPersistTaps="handled">
            <Chip label={t("media.search.allGenres")} active={!genre} onPress={() => setGenre("")} />
            {availableGenres.map((g) => (
              <Chip key={g} label={g} active={genre === g} onPress={() => setGenre(genre === g ? "" : g)} />
            ))}
          </ScrollView>

          <Text style={[styles.filterLabel, { color: theme.colors.textMuted }]}>{t("media.search.sortBy")}</Text>
          <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.scrollChips} keyboardShouldPersistTaps="handled">
            {sortOptions.map((opt) => (
              <Chip
                key={opt.label}
                label={opt.label}
                active={sortField === opt.field && sortOrder === opt.order}
                onPress={() => {
                  setSortField(opt.field);
                  setSortOrder(opt.order);
                }}
              />
            ))}
          </ScrollView>

          <Text style={[styles.filterLabel, { color: theme.colors.textMuted }]}>{t("media.search.year")}</Text>
          <View style={{ flexDirection: "row", gap: 8 }}>
            <YearInput label={t("media.search.fromYear")} value={yearMin} onChange={setYearMin} />
            <YearInput label={t("media.search.toYear")} value={yearMax} onChange={setYearMax} />
          </View>
        </View>
      )}

      {count > 0 && (
        <Text style={{ color: theme.colors.textMuted, fontSize: 13 }}>
          {t("media.search.resultCount", { count })}{" "}
          {t("media.search.resultFor", { query })}
        </Text>
      )}
    </View>
  );

  const failed = searchKind === "media" ? isError : musicIsError;
  const loading = searchKind === "media" ? isLoading : musicLoading;
  const message = (icon: keyof typeof Ionicons.glyphMap, title: string, body: string) => (
    <View style={styles.message}>
      <Ionicons name={icon} size={40} color={theme.colors.textMuted} style={{ marginBottom: 10 }} />
      <Text style={{ color: theme.colors.text, fontSize: 16, fontWeight: "600", textAlign: "center" }}>{title}</Text>
      <Text style={{ color: theme.colors.textMuted, fontSize: 13, textAlign: "center", marginTop: 6 }}>{body}</Text>
    </View>
  );

  function emptyState() {
    if (!hasQuery) {
      if (searchHistory.length === 0) return message("search-outline", t("media.search.searchLibrary"), t("media.search.searchLibraryDesc"));
      return (
        <View>
          <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
            <Text style={{ color: theme.colors.text, fontSize: 16, fontWeight: "600" }}>
              {t("media.search.recentSearches") || "Recent Searches"}
            </Text>
            <Pressable onPress={clearHistory} accessibilityRole="button" style={{ minHeight: 44, paddingLeft: 16, justifyContent: "center" }}>
              <Text style={{ color: theme.colors.accent, fontSize: 13 }}>{t("common.clearAll") || "Clear"}</Text>
            </Pressable>
          </View>
          {searchHistory.map((h) => (
            <View key={h} style={[styles.recent, { borderBottomColor: theme.colors.border }]}>
              <Pressable onPress={() => router.setParams({ q: h })} style={styles.recentMain}>
                <Ionicons name="time-outline" size={16} color={theme.colors.textMuted} />
                <Text style={{ color: theme.colors.text, fontSize: 14, flex: 1 }}>{h}</Text>
                <Ionicons name="arrow-up-outline" size={14} color={theme.colors.textMuted} style={{ transform: [{ rotate: "-45deg" }] }} />
              </Pressable>
              <Pressable
                onPress={() => removeHistoryEntry(h)}
                accessibilityRole="button"
                accessibilityLabel={t("common.removeItem", { item: h })}
                style={styles.recentRemove}
              >
                <Ionicons name="close" size={16} color={theme.colors.textMuted} />
              </Pressable>
            </View>
          ))}
        </View>
      );
    }
    if (failed) {
      return (
        <View style={styles.message}>
          <Text style={{ color: theme.colors.textMuted }}>{t("common.loadError")}</Text>
          <Pressable
            onPress={() => (searchKind === "media" ? refetch() : refetchMusic())}
            accessibilityRole="button"
            style={{ minHeight: 44, paddingHorizontal: 16, justifyContent: "center" }}
          >
            <Text style={{ color: theme.colors.accent }}>{t("common.retry")}</Text>
          </Pressable>
        </View>
      );
    }
    if (loading) {
      return Array.from({ length: 6 }).map((_, i) => (
        <View key={i} style={[styles.row, { marginBottom: theme.spacing.sm }]}>
          <Skeleton width={48} height={72} borderRadius={theme.radii.sm} />
          <View style={{ flex: 1, marginLeft: 12 }}>
            <Skeleton width="70%" height={15} borderRadius={4} />
            <Skeleton width="40%" height={12} borderRadius={4} style={{ marginTop: 6 }} />
          </View>
        </View>
      ));
    }
    return message(
      searchKind === "music" ? "musical-notes-outline" : "search-outline",
      t("media.search.noResultsFor", { query }),
      t("media.search.noResultsDesc"),
    );
  }

  const listProps = {
    ListHeaderComponent: header,
    ListEmptyComponent: <>{emptyState()}</>,
    ItemSeparatorComponent: Separator,
    contentContainerStyle: {
      paddingTop: theme.spacing.md,
      paddingBottom: theme.spacing.md + insets.bottom,
      paddingLeft: theme.spacing.md,
      paddingRight: theme.spacing.md + insets.right,
    },
    keyboardShouldPersistTaps: "handled" as const,
    windowSize: 5,
  };

  return (
    <View style={{ flex: 1, backgroundColor: theme.colors.bg, paddingBottom: keyboardHeight }}>
      {searchKind === "music" ? (
        <FlatList key="music" data={hasQuery ? musicItems : NO_TRACKS} keyExtractor={searchKeyExtractor} renderItem={renderMusicItem} {...listProps} />
      ) : (
        <FlatList key="media" data={hasQuery ? items : NO_ITEMS} keyExtractor={searchKeyExtractor} renderItem={renderItem} {...listProps} />
      )}
    </View>
  );
}

const NO_ITEMS: V1MediaItem[] = [];
const NO_TRACKS: V1Track[] = [];

function Separator() {
  return <View style={styles.separator} />;
}

function Chip({ label, active = false, muted = false, onPress }: { label: string; active?: boolean; muted?: boolean; onPress: () => void }) {
  const theme = useTheme();
  return (
    <TouchableOpacity
      activeOpacity={0.7}
      onPress={onPress}
      accessibilityRole="button"
      accessibilityState={{ selected: active }}
      style={[styles.chip, { backgroundColor: active ? theme.colors.accent : theme.colors.surfaceRaised, borderRadius: theme.radii.sm }]}
    >
      <Text style={{ color: active ? theme.colors.onAccent : muted ? theme.colors.textMuted : theme.colors.text, fontSize: 13 }}>{label}</Text>
    </TouchableOpacity>
  );
}

function YearInput({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  const theme = useTheme();
  return (
    <TextInput
      disableFullscreenUI
      placeholder={label}
      accessibilityLabel={label}
      placeholderTextColor={theme.colors.textMuted}
      value={value}
      onChangeText={(v) => onChange(v.replace(/\D/g, ""))}
      keyboardType="number-pad"
      maxLength={4}
      style={{
        flex: 1,
        minHeight: 40,
        backgroundColor: theme.colors.bg,
        color: theme.colors.text,
        borderRadius: theme.radii.sm,
        paddingVertical: 8,
        paddingHorizontal: 10,
        fontSize: 13,
        borderWidth: 1,
        borderColor: theme.colors.border,
      }}
    />
  );
}

const styles = StyleSheet.create({
  wrap: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  scrollChips: { gap: 6 },
  chip: { paddingHorizontal: 12, minHeight: 36, justifyContent: "center" },
  filtersPanel: { padding: 12, gap: 8 },
  filterLabel: { fontSize: 11, fontWeight: "700", textTransform: "uppercase", letterSpacing: 0.5 },
  message: { alignItems: "center", paddingVertical: 24, paddingHorizontal: 24 },
  recent: { flexDirection: "row", alignItems: "center", borderBottomWidth: StyleSheet.hairlineWidth },
  recentMain: { flexDirection: "row", alignItems: "center", gap: 10, flex: 1, minHeight: 44 },
  recentRemove: { width: 44, height: 44, alignItems: "center", justifyContent: "center" },
  row: {
    flexDirection: "row",
    alignItems: "center",
    padding: 10,
  },
  thumb: { width: 48, height: 72, marginRight: 12 },
  musicThumb: { width: 48, height: 48, marginRight: 12 },
  info: { flex: 1 },
  title: { fontSize: 15, fontWeight: "600" },
  meta: { fontSize: 12, marginTop: 2 },
  separator: { height: 8 },
});
