import { Folder, X, Download, Play } from "lucide-react";
import { createLazyFileRoute, Link, useRouter } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { itemTypeKey } from "@/features/library/itemTypeKey";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { Spinner } from "@/components/ui/Spinner";
import { BackButton } from "@/components/ui/BackButton";
import { EmptyState } from "@/components/ui/EmptyState";
import { FetchErrorState } from "@/components/ui/FetchErrorState";
import { toast, useAuthStore, useMusicPlayerStore, type MusicTrack } from "@evey/store";
import { startTokenDownload } from "@/utils/downloadToken";
import { usePlaylistDetail, useRemoveFromPlaylist, type PlaylistItem } from "@/features/playlist/api";
import { SmartPlaylistRulesEditor } from "@/features/playlist/SmartPlaylistRulesEditor";
import { useDemoLock } from "@/hooks/useDemoMode";
import { playlistRefParams, usePlayPlaylist } from "@evey/client";

export const Route = createLazyFileRoute("/_auth/playlists/$playlistId")({
  component: PlaylistDetail,
});

// A playlist row of a music track, as the music player takes it. A track is
// not a media item: everything here comes from the playlist answer.
function toMusicTrack(item: PlaylistItem): MusicTrack {
  return {
    ID: item.media_item_id,
    Title: item.title ?? "",
    Artist: item.artist ?? "",
    Album: item.album ?? "",
    AlbumArtist: "",
    Year: 0,
    TrackNumber: 0,
    DiskNumber: 0,
    Duration: item.duration ?? 0,
    FilePath: "",
    MimeType: "",
    Genre: "",
    CoverArtURL: item.cover_art_url ?? "",
  };
}

function PlaylistItemRow({ item, playlistId, playlistType, onPlayTrack, onPlayFrom, starting }: { item: PlaylistItem; playlistId: string; playlistType: string; onPlayTrack: (item: PlaylistItem) => void; onPlayFrom: (item: PlaylistItem) => void; starting: boolean }) {
  const { t } = useTranslation();
  const { lock } = useDemoLock();
  const remove = useRemoveFromPlaylist();
  const typeKey = itemTypeKey(item.type);

  return (
    <div
      className="flex items-center gap-3 px-4 py-3 transition-colors-fast hover:bg-[var(--surface-raised)] text-[var(--text)]"
    >
      <span className="text-sm w-8 flex-shrink-0 font-mono text-[var(--accent)]">
        {item.sort_order != null ? item.sort_order + 1 : "-"}
      </span>
      {item.media_type === "music" ? (
        // A track has no video page (/media/<track id> answers 404): it plays.
        <button
          type="button"
          onClick={() => onPlayTrack(item)}
          className="text-sm flex-1 truncate text-left hover:underline"
        >
          {item.title ?? item.media_item_id}
        </button>
      ) : (
        <div className="flex-1 min-w-0">
          <Link
            to="/media/$mediaId"
            params={{ mediaId: item.media_item_id }}
            className="block text-sm truncate hover:underline"
          >
            {item.title ?? item.media_item_id}
          </Link>
          {/* A phone has no room beside the title for the badge and the year. */}
          <span className="hidden phone:block text-xs truncate text-[var(--text-muted)]" aria-hidden="true">
            {[typeKey && t(typeKey), item.year || null].filter(Boolean).join(" · ")}
          </span>
        </div>
      )}
      {item.media_type === "music" && item.artist && (
        <span className="text-xs flex-shrink-0 text-[var(--text-muted)]">{item.artist}</span>
      )}
      {typeKey && (
        <span className="phone:sr-only flex-shrink-0"><Badge variant="default">{t(typeKey)}</Badge></span>
      )}
      {!!item.year && (
        <span className="phone:sr-only text-xs flex-shrink-0 text-[var(--text-muted)]">{item.year}</span>
      )}
      {item.media_type !== "music" && (
        <button
          type="button"
          onClick={() => onPlayFrom(item)}
          disabled={starting}
          className="p-1 phone:p-3 phone:-my-2 rounded hover:bg-[var(--surface-raised)] transition-colors-fast flex-shrink-0 text-[var(--accent)]"
          title={t("media.playlist.playFrom")}
          aria-label={`${t("media.playlist.playFrom")}: ${item.title ?? item.media_item_id}`}
        >
          <Play size={16} fill="currentColor" aria-hidden="true" />
        </button>
      )}
      {playlistType === "manual" && (
        <button
          {...lock}
          onClick={() => {
            remove.mutate(
              { playlistId, mediaItemId: item.media_item_id },
              {
                onSuccess: () => toast.success(t("media.playlist.removedFromPlaylist")),
                onError: () => toast.error(t("media.playlist.failedRemove")),
              },
            );
          }}
          disabled={!!lock.disabled || (remove.isPending)}
          className="p-1 phone:p-3 phone:-my-2 phone:-mr-3 rounded hover:bg-[var(--surface-raised)] transition-colors-fast flex-shrink-0 text-[var(--text-muted)]"
          title={t("common.remove")}
          aria-label={t("common.remove")}
        >
          <X size={16} aria-hidden="true" />
        </button>
      )}
    </div>
  );
}

function PlaylistDetail() {
  const { t } = useTranslation();
  const { playlistId } = Route.useParams();
  const { data: playlist, isLoading, isError, error, refetch } = usePlaylistDetail(playlistId);
  const accessToken = useAuthStore((s) => s.accessToken);
  const play = useMusicPlayerStore((s) => s.play);
  const router = useRouter();
  const { play: playVideos, pending: starting } = usePlayPlaylist({
    playlistId,
    items: playlist?.items ?? [],
    onPlay: ({ item }, ref) => void router.navigate({ to: "/player/$mediaId", params: { mediaId: item.id }, search: playlistRefParams(ref) }),
    onEmpty: () => toast.info(t("common.playAllEmpty")),
    onError: () => toast.error(t("common.error")),
  });

  if (isLoading) {
    return (
      <div className="flex justify-center py-16"><Spinner /></div>
    );
  }

  // A failed fetch is NOT "this playlist does not exist". Both used to render
  // the same sentence, so a server that did not answer told the user their
  // playlist was gone - and offered nothing to do about it.
  if (isError) {
    return <FetchErrorState error={error} onRetry={() => void refetch()} />;
  }

  if (!playlist) {
    return (
      <div className="text-center py-16 text-[var(--text-muted)]">
        {t("media.playlist.notFound")}
      </div>
    );
  }

  const items = playlist.items ?? [];
  const playTrack = (picked: PlaylistItem) => {
    // The playlist's tracks, so the player carries on after this one.
    const queue = items.filter((it) => it.media_type === "music").map(toMusicTrack);
    play(toMusicTrack(picked), queue, { type: "playlist", id: playlistId, label: playlist.name });
  };
  // Music and video have a player each: a mixed playlist plays the kind it opens with.
  const playAll = () => (items[0].media_type === "music" ? playTrack(items[0]) : void playVideos());

  return (
    <div>
      <BackButton fallback="/playlists" className="mb-4" />
      <div className="flex items-center justify-between gap-3 mb-2">
        <div className="flex items-center gap-3 min-w-0">
          <h1 className="text-2xl font-bold truncate text-[var(--text)]">{playlist.name}</h1>
          <Badge variant={playlist.type === "smart" ? "warning" : "info"}>{t(playlist.type === "smart" ? "media.playlist.typeSmart" : "media.playlist.typeManual")}</Badge>
        </div>
        <div className="flex items-center gap-2 flex-shrink-0">
        {items.length > 0 && (
          <Button size="sm" onClick={playAll} disabled={starting} className="phone:h-10">
            <Play size={16} fill="currentColor" aria-hidden="true" />
            {t("common.playAll")}
          </Button>
        )}
        {items.length > 0 && accessToken && (
          <button
            type="button"
            onClick={async () => {
              // Click-time mint: the account JWT must not ride in the URL
              // (proxy logs, history) - see utils/downloadToken.ts.
              try {
                await startTokenDownload(`/api/v1/playlists/${playlistId}/download`, playlistId, `${playlist.name ?? "playlist"}.zip`);
              } catch {
                toast.error(t("common.error"));
              }
            }}
            data-testid="playlist-download-btn"
            aria-label={t("media.playlist.download")}
            className="inline-flex items-center gap-2 px-3 py-1.5 phone:h-10 rounded-[var(--radius-md)] text-sm font-medium bg-transparent hover:bg-[var(--surface-raised)] text-[var(--text-muted)] transition-colors-fast flex-shrink-0 cursor-pointer"
          >
            <Download size={16} />
            <span className="max-sm:hidden">{t("media.playlist.download")}</span>
          </button>
        )}
        </div>
      </div>
      {playlist.description && (
        <p className="text-sm mb-4 text-[var(--text-muted)]">{playlist.description}</p>
      )}

      {playlist.type === "smart" && (
        <SmartPlaylistRulesEditor
          playlistId={playlistId}
          initialRules={playlist.rules ?? []}
        />
      )}

      {items.length === 0 ? (
        <div className="rounded-[var(--radius-lg)] bg-[var(--surface)] border border-[var(--border)]">
          <EmptyState
            icon={<Folder size={48} strokeWidth={1.5} />}
            title={t("media.playlist.noItems")}
            description={playlist.type === "smart" ? t("media.playlist.noItemsSmart") : t("media.playlist.noItemsManual")}
          />
        </div>
      ) : (
        <div className="border border-[var(--border)] rounded-[var(--radius-md)]">
          <div className="divide-y divide-[var(--border)]">
            {items.map((item) => (
              <PlaylistItemRow
                key={item.media_item_id}
                item={item}
                playlistId={playlistId}
                playlistType={playlist.type}
                onPlayTrack={playTrack}
                onPlayFrom={(picked) => void playVideos(picked.media_item_id)}
                starting={starting}
              />
            ))}
          </div>
          <div className="px-4 py-2 text-xs text-[var(--text-muted)] border-t border-[var(--border)]">
            {t("common.item", { count: items.length })}
          </div>
        </div>
      )}
    </div>
  );
}
