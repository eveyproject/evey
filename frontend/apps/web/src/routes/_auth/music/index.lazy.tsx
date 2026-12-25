import { useState } from "react";
import { createLazyFileRoute } from "@tanstack/react-router";
import { useMusicPlayerStore, type MusicSource } from "@evey/store";
import { useTranslation } from "react-i18next";
import { useDebounce } from "@/hooks/useDebounce";
import { ListMusic, Shuffle } from "lucide-react";
import { ICON } from "@/constants/iconSizes";
import { FetchErrorState } from "@/components/ui/FetchErrorState";
import { shuffleTracks } from "@/features/music/musicFormat";
import { useMusicLibraries, useMusicTracks, useMusicAlbums, useMusicArtists, fetchShuffledTracks, type Track } from "@/features/music/musicQueries";
import { TracksTab } from "@/features/music/TracksTab";
import { AlbumsTab } from "@/features/music/AlbumsTab";
import { ArtistsTab } from "@/features/music/ArtistsTab";
import { PlaylistsTab } from "@/features/music/PlaylistsTab";
import { AlbumHeader } from "@/features/music/AlbumHeader";
import { QueueSidebar } from "@/features/music/QueueSidebar";
import { isPhoneWidth, setQueueSheetOpen } from "@/features/music/queueSheet";
import { useAddToQueue } from "@/features/music/useAddToQueue";

export const Route = createLazyFileRoute("/_auth/music/")({
  component: MusicPage,
});

type Tab = "albums" | "tracks" | "artists" | "playlists";

function MusicPage() {
  const { t } = useTranslation();
  const urlSearch = Route.useSearch();
  const [tab, setTab] = useState<Tab>(urlSearch.tab ?? "albums");
  const [selectedLibraryID, setSelectedLibraryID] = useState<string | undefined>(urlSearch.libraryId);
  const playing = useMusicPlayerStore((s) => s.playing);
  const playInStore = useMusicPlayerStore((s) => s.play);
  const queueLength = useMusicPlayerStore((s) => s.queue.length);
  const addToQueue = useAddToQueue();
  // Below the large breakpoint the queue is not a column: a button opens it
  // above the tabs.
  const [queueOpen, setQueueOpen] = useState(false);
  const [searchInput, setSearchInput] = useState("");
  const [albumFilter, setAlbumFilter] = useState<string | null>(urlSearch.album ?? null);
  const [artistFilter, setArtistFilter] = useState<string | null>(urlSearch.artist ?? null);
  const [genreFilter, setGenreFilter] = useState<string>("");
  const [yearFilter, setYearFilter] = useState<number>(0);
  const [artistSelectFilter, setArtistSelectFilter] = useState<string>("");
  const search = useDebounce(searchInput, 300);

  const { data: libraries, isLoading: libLoading, isError: libError, error: libErrorObj, refetch: refetchLibraries } = useMusicLibraries();

  const firstLib = libraries?.[0];
  const activeLibraryID = selectedLibraryID ?? firstLib?.id;

  const {
    data: tracks,
    isLoading: tracksLoading,
    isError: tracksError,
    error: tracksErrorObj,
    refetch: refetchTracks,
    hasNextPage: tracksHasMore,
    isFetchingNextPage: tracksLoadingMore,
    fetchNextPage: fetchMoreTracks,
  } = useMusicTracks(activeLibraryID, search, albumFilter ?? undefined);
  const { data: albums, isLoading: albumsLoading, isError: albumsError, error: albumsErrorObj, refetch: refetchAlbums } = useMusicAlbums(activeLibraryID);
  const { data: artists, isLoading: artistsLoading, isError: artistsError, error: artistsErrorObj, refetch: refetchArtists } = useMusicArtists(activeLibraryID);

  // albumFilter holds the opaque album id; resolve a human label for the chip /
  // play-source from the loaded album list, falling back to a loaded track's
  // album name (covers a bookmarked URL before the album list arrives).
  const openAlbum = albumFilter ? albums?.find((a) => a.ID === albumFilter) : undefined;
  const albumLabel = albumFilter ? (openAlbum?.Title || tracks?.[0]?.Album || "") : "";
  const albumSource: MusicSource | undefined = albumFilter
    ? { type: "album", id: albumFilter, label: albumLabel || albumFilter }
    : undefined;

  function handlePlay(t: Track, allTracks: Track[], source?: MusicSource) {
    playInStore(t, allTracks, source);
  }

  // Ephemeral shuffle - no saved playlist. Over the plain listing the draw is
  // server-side, from the whole library: the loaded pages are only the first
  // tracks. An album or a search is already loaded in full, so it shuffles
  // what is on screen.
  async function playRandom() {
    if (!albumFilter && !search && activeLibraryID) {
      try {
        const drawn = await fetchShuffledTracks(activeLibraryID);
        if (drawn.length > 0) handlePlay(drawn[0], drawn);
        return;
      } catch {
        // Fall back to the loaded tracks rather than doing nothing.
      }
    }
    const pool = tracks ?? [];
    if (pool.length === 0) return;
    const shuffled = shuffleTracks(pool);
    handlePlay(shuffled[0], shuffled);
  }

  const tabClass = (active: boolean) =>
    `px-4 py-1.5 phone:px-1 phone:flex-1 phone:min-h-10 rounded-[var(--radius-sm)] border-none cursor-pointer text-sm transition-colors-fast ${
      active
        ? "font-semibold bg-[var(--accent)] text-[var(--filter-active-text)]"
        : "font-normal bg-transparent text-[var(--text-secondary)]"
    }`;

  if (libLoading) {
    return (
      <div className="flex-1 p-6">
        <div className="animate-pulse h-8 w-48 rounded mb-6 bg-[var(--surface-raised)]" />
      </div>
    );
  }

  if (libError) {
    // Without this branch a failed fetch fell through to "no libraries",
    // telling the user their music collection vanished instead of the server
    // being unreachable.
    return (
      <div className="flex-1 p-6">
        <FetchErrorState error={libErrorObj} onRetry={() => void refetchLibraries()} />
      </div>
    );
  }

  if (!libraries || libraries.length === 0) {
    return (
      <div className="flex-1 p-6">
        <p className="text-[var(--text-muted)]">{t("media.music.noLibraries")}</p>
      </div>
    );
  }

  return (
    <div className={`flex-1 p-6 phone:px-0 phone:pt-0 ${playing ? "pb-[160px] sm:pb-[80px]" : ""}`}>
      <div className="flex flex-col sm:flex-row sm:items-center gap-4 phone:gap-3 mb-4 phone:mb-3">
        <h1 className="text-2xl font-bold text-[var(--text)]">
          {t("media.music.title")}
        </h1>

        {libraries.length > 1 && (
          <select
            value={activeLibraryID ?? ""}
            aria-label={t("media.library.selectLibrary")}
            onChange={(e) => setSelectedLibraryID(e.target.value)}
            className="text-sm px-3 py-1.5 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--surface-raised)] text-[var(--text)] cursor-pointer"
          >
            {libraries.map((lib) => (
              <option key={lib.id} value={lib.id}>{lib.name}</option>
            ))}
          </select>
        )}

        <div className="contents phone:flex phone:gap-2 phone-land:ml-auto">
        <button
          type="button"
          onClick={() => {
            if (isPhoneWidth()) setQueueSheetOpen(true);
            else setQueueOpen((v) => !v);
          }}
          aria-expanded={queueOpen}
          className="lg:hidden sm:ml-auto phone:flex-1 phone:justify-center phone:min-h-10 whitespace-nowrap inline-flex items-center gap-2 px-4 py-1.5 rounded-[var(--radius-sm)] text-sm border border-[var(--border)] bg-[var(--surface-raised)] text-[var(--text)] cursor-pointer"
        >
          <ListMusic size={ICON.md} aria-hidden="true" />
          {t("media.music.queue")} ({queueLength})
        </button>

        {(tracks?.length ?? 0) > 0 && (
          <button
            type="button"
            onClick={() => { void playRandom(); }}
            data-testid="music-shuffle-play"
            className="lg:ml-auto phone:flex-1 phone:justify-center phone:min-h-10 whitespace-nowrap inline-flex items-center gap-2 px-4 py-1.5 rounded-[var(--radius-sm)] text-sm font-medium bg-[var(--accent)] text-[var(--filter-active-text)] border-none cursor-pointer"
          >
            <Shuffle size={ICON.md} aria-hidden="true" />
            {t("media.music.playRandom")}
          </button>
        )}
        </div>
      </div>

      {queueOpen && <QueueSidebar className="lg:hidden mb-6" />}

      <div className="lg:grid lg:grid-cols-[minmax(0,1fr)_280px] xl:grid-cols-[minmax(0,1fr)_320px] lg:gap-6 lg:items-start">
      <div className="min-w-0">
      <div className="flex flex-wrap gap-2 mb-6 phone:flex-nowrap phone:gap-1 phone:mb-4">
        {(["albums", "tracks", "artists", "playlists"] as Tab[]).map((tabKey) => (
          <button key={tabKey} className={tabClass(tab === tabKey)} onClick={() => setTab(tabKey)}>
            {t(`media.music.${tabKey}`)}
          </button>
        ))}
      </div>

      {tab === "tracks" && openAlbum && (tracks?.length ?? 0) > 0 && (
        <AlbumHeader
          album={openAlbum}
          onPlay={() => handlePlay(tracks![0], tracks!, albumSource)}
          onAddToQueue={() => void addToQueue({ kind: "music-album", album: openAlbum, libraryID: activeLibraryID ?? "" })}
          onShuffle={() => {
            const shuffled = shuffleTracks(tracks!);
            handlePlay(shuffled[0], shuffled, albumSource);
          }}
        />
      )}
      {tab === "tracks" && (
        <TracksTab
          allTracks={tracks ?? []}
          loading={tracksLoading}
          isError={tracksError}
          error={tracksErrorObj}
          onRetry={() => void refetchTracks()}
          playing={playing}
          onPlay={(tr, filtered) =>
            handlePlay(
              tr,
              filtered,
              albumSource
                ?? (artistFilter
                  ? { type: "artist", id: artistFilter, label: artistFilter }
                  : undefined),
            )
          }
          search={searchInput}
          onSearchChange={setSearchInput}
          albumFilter={albumFilter}
          albumLabel={albumLabel}
          artistFilter={artistFilter}
          onClearAlbumFilter={() => setAlbumFilter(null)}
          onClearArtistFilter={() => setArtistFilter(null)}
          genreFilter={genreFilter}
          yearFilter={yearFilter}
          artistSelectFilter={artistSelectFilter}
          onGenreChange={setGenreFilter}
          onYearChange={setYearFilter}
          onArtistSelectChange={setArtistSelectFilter}
          hasMore={tracksHasMore}
          isLoadingMore={tracksLoadingMore}
          onLoadMore={() => { void fetchMoreTracks(); }}
        />
      )}
      {tab === "albums" && (
        <AlbumsTab
          albums={albums ?? []}
          loading={albumsLoading}
          isError={albumsError}
          error={albumsErrorObj}
          onRetry={() => void refetchAlbums()}
          libraryID={activeLibraryID}
          onAlbumClick={(a) => { setAlbumFilter(a.ID); setArtistFilter(null); setTab("tracks"); }}
        />
      )}
      {tab === "artists" && (
        <ArtistsTab
          artists={artists ?? []}
          loading={artistsLoading}
          isError={artistsError}
          error={artistsErrorObj}
          onRetry={() => void refetchArtists()}
          onArtistClick={(a) => { setArtistFilter(a.Name); setAlbumFilter(null); setTab("tracks"); }}
        />
      )}
      {tab === "playlists" && (
        <PlaylistsTab allTracks={tracks ?? []} onPlay={(tr, all, source) => handlePlay(tr, all, source)} libraryID={activeLibraryID} />
      )}

      </div>
      <QueueSidebar className="hidden lg:flex sticky top-4" />
      </div>
    </div>
  );
}
