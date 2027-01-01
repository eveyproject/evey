# Libraries and metadata

A **library** is one kind of media (films, series, music or photos) in one or
more folders. Evey reads the folders, recognises each file from its name, and
fetches its details from the internet: title, summary, poster, cast,
ratings. These details are called **metadata**. For films and series, they
come from The Movie Database (TMDB), a free online film database.

The three things you will do first come first on this page: add a library,
name your files, fix a wrong match. How scans work, music and photos,
collections and the metadata sources come after.

<figure class="evey-shot" markdown="span">
  ![Admin → Libraries on the demo server](../images/admin-libraries.webp){ loading=lazy }
  <figcaption><strong>Admin → Libraries</strong>: one row per library, with its folders, its item count and its last scan.</figcaption>
</figure>

## Add a library

1. **Admin → Libraries → Add Library**.
2. Give it a **Name** and a **Type**. Keep films and series in separate
   libraries: the type tells the scanner what to look for.
3. Under **Paths**, pick a folder from the list, or **Enter custom path...**
   to type one; **+ Add Path** adds a second folder to the same library.
4. Press **Create Library**. Evey reads the folders within a couple of
   minutes; press **Scan** on the library's row to start right away. Posters
   and summaries arrive in the background, so a large library fills in over
   a few minutes.

| Type | Recognised as | Metadata from |
| --- | --- | --- |
| **Movies** | One film per file (or per folder) | TMDB, completed by OMDb when a key is set |
| **TV Shows** | Series, seasons, episodes | TMDB |
| **Music** | Artists, albums, tracks | The files' tags; covers from the files, the album folder, Cover Art Archive (MusicBrainz), then iTunes |
| **Photos** | Albums, pictures with their shooting details | The files |

!!! note "Folders are named as Evey sees them"
    The folder list shows the folders as Evey sees them, inside its
    container. With the compose file from [Install](../installation.md), your
    media folder is `/media`. So a folder `/srv/media/films` on your computer
    is `/media/films` in Evey. A second media folder (`/media2`) works the
    same way.

## Name files so they are recognised

The scanner recognises names like these:

```text
/media/films/The Mirror (1999)/The Mirror (1999) 1080p.mkv
/media/films/Lantern.2010.1080p.BluRay.x264.mkv
/media/series/The Outpost/Season 01/The.Outpost.S01E05.720p.mkv
/media/series/Quiet Storm/Quiet.Storm.03x10.mkv
```

- **For a film**, the year matters most: `The Mirror (1999)`.
- **For an episode**, the season and episode number: `S01E05` or `1x05`.
- Extra words in the name are ignored: resolution, source, codec, audio,
  language tags such as `VOSTFR` or `MULTI`, editions such as "Director's
  Cut".

If your files carry a word Evey does not ignore yet, add it in **Admin →
Server Config → Parser tokens**: **Extra quality tokens** for single words
(`HDRIP`), **Extra edition suffixes** for phrases. It applies from the next
scan.

## Fix a wrong or missing title

A film shows the poster of another film with the same name? The quickest
fix:

1. Open the title and choose **Edit Metadata**.
2. Press **Identify on TMDB**, search for the right title.
3. Press **Use this match**.

Other options in **Edit Metadata**:

- **Edit a field by hand.** A value you change is kept: later refreshes do
  not overwrite it. Changing **TMDB ID** or **IMDB ID** fetches the details
  of that id when you save.
- **Refresh metadata** fetches the details again for the current match.
- **Reset metadata** and **Re-match metadata** start over from the file name
  and drop your edits. Reset also removes the artwork and cast, and the
  seasons and episodes of a series.

For a whole library, the row in **Admin → Libraries** offers:

- **Match orphans only** tries again for the files that were never
  recognised. It is fast.
- **Re-match all from TMDB** searches again for every title. It is slow. Use
  it after renaming many files.
  Titles you identified by hand keep their match.
- **Repair sagas** joins films that belong to no collection back to their
  saga, when the other films of the saga are already in the library.

## How new files are picked up

You do not need to do anything: a new, renamed or deleted file shows up in
Evey within a few minutes.

To force it, or to add a regular full scan, use the library's row:

| Action | What it does |
| --- | --- |
| **Scan** | Reads the folders now. The row shows **Scanning...**, then the result. A folder that could not be read is named. |
| **Schedule** | A full scan **Every 6 hours**, **Every 12 hours**, **Daily (3 AM)**, **Weekly (Sunday 3 AM)**, or on a **Cron expression**. |

A file still being copied is left alone until it has gone a minute without a
write. An empty file is ignored: it gets no entry, and the entry of a file
that turned empty is removed.

??? info "How the server checks the folders"

    - The server reads every library at each start, then every 2 minutes
      (**Admin → Server Config → Libraries → Periodic scan interval**,
      applied on restart). While something is playing, it waits 15 minutes
      between reads, so that it does not slow playback down.
    - It can also be told by the system when a file changes (**Admin →
      Server Config → Libraries → Library file watcher**), for the
      libraries whose realtime monitoring is on. To check that this still
      works, it writes a small test file into the folder for a few seconds.
      A library where this is proven to work is read once an hour instead of
      every 2 minutes.
    - The web and phone library forms both have a **Realtime monitoring**
      switch, on by default for a new library; with it off, the reads every
      2 minutes pick up the files.

!!! note "Network shares"
    On an NFS or SMB share, a file written by another machine sends no
    signal to the server. The regular reads find it.

## The trash folder

A plugin page granted `media.trash` (the Librarian, for duplicates) can
offer to move files to the trash. Evey asks first, in its own window that
names each file, its path, size and quality. On yes, the file goes, with its
subtitles and `.nfo`, to `.evey-trash` at the root of its library, under the
same folders, and the title leaves Evey.

Moving to the trash deletes nothing from the disk. To bring a file back, use
**Undo** on the plugin page right after, or move it to where it was and scan
the library. Evey never scans that folder: what is in the trash is not in
the library. A library on a read-only mount cannot use the trash: the move
is refused and the title stays.

The same plugin page can list what the trash holds across the libraries
(where each file was, its size, when it got there), put files back, and
offer to empty the trash, in whole or file by file. Emptying is the one
step that deletes: Evey asks first, in its own window that gives the number
of files, the space freed and the path of each one. On yes, each file is
deleted from the disk with its subtitles and `.nfo`, and nothing brings it
back. Only files inside `.evey-trash` can be deleted this way. You can also
empty `.evey-trash` by hand.

Evey keeps a record of each file it moves to the trash, so the list can say
what the file was: its title (for an episode, its series, season and
episode), its poster, who moved it, when, and why. The reason is the one the
plugin gave: a duplicate of a film whose other copy was kept, an episode the
other entry of its series already has, or a move by hand; for the first two
the list names the file that was kept instead. The record goes when the file
is put back or deleted. A file trashed before records were kept, or dropped
into `.evey-trash` by hand, is listed with its path and size alone.

A selection is moved, or put back, in one request whatever its size (200
files at most a call), and the audit log keeps one entry for the call with
the number of files and the first fifty.

On pooled disks (mergerfs, unRAID) the trash folder can sit on another disk
than the file. The file then gets there the way `mv` does it: copied, checked,
then removed from its old place. For a large film that takes the time of a
copy, a few minutes on spinning disks; the original stays untouched until the
copy is whole.
That copy runs in the background: the confirmation closes at once, the
plugin page shows the move as in progress, and an Evey notification tells the
administrators when it is done, or why the file stayed.

## Merge two entries of one series

Evey files an episode by the series title in its file name, so a series
whose files name it two ways (`Quiet Storm S02E01.mkv` in one folder,
`Quiet Storm the long way S02E02.mkv` in another) shows up twice. An
administrator can merge one entry, the source, into the other, the target.
Both must be in the same library and be the same series: the same TMDB id,
else the same IMDb id, else the same title and year. Until they are, the
merge is refused: an entry Evey never identified must be identified first
(see [Fix a wrong or missing title](#fix-a-wrong-or-missing-title)).

For each episode of the source, the file moves into the target's folder,
under a season folder of the same name, with its subtitles and `.nfo`. A
file whose name states the source's title takes the target's in its place,
the rest of the name kept: left as it was, the next scan would file it under
a second entry again. The episode joins the target's season of the same
number and keeps its watch history, its resume position and its tracks.

An episode stays where it is when the target already has that season and
episode, when a file is in the way at the destination (nothing is ever
overwritten), when its entry names a file that is no longer on disk (scan
the library, then merge again), when it lies outside the library's
folders or behind a symbolic link, or when no name would make a scan file it
under the target. Once the source holds nothing more it leaves the library,
and the folders the merge emptied are removed. What was attached to the
source entry itself is not carried over: its favourite, rating, watched mark
and custom artwork.

Two admin endpoints do it. `POST /api/v1/admin/media/series/merge/preview`
with `{"sourceId": "...", "targetId": "..."}` says what would happen, episode
by episode, and changes nothing. `POST /api/v1/admin/media/series/merge` with
the same body does it and reports what moved, what stayed and why; the audit
log keeps one entry for the merge. A merge waits for a running scan of the
library to end and is refused if it does not: try again. Between two folders
of a library, or on pooled disks, a file is copied, checked, then removed
from its old place, and the answer comes once every file is done.

## Music libraries

The scanner reads MP3, FLAC, M4A, OGG, Opus, WAV and AAC files, and takes each
track from its tags: title (the file name when it is missing), artist, album
artist, album, year, track and disc numbers, genre. Artists are grouped by
album artist, or by artist when that tag is empty.

**An album is a folder.** Keep each album in one folder. Evey groups tracks
by the folder they are in, not by their album tag. So two folders with the
same album tag make two albums, and an album split into `CD1` and `CD2`
subfolders shows as two. In an album, tracks are ordered by disc number,
then track number, and the album takes the name most of its tracks carry.

The cover is the picture embedded in the files, otherwise an image in the album
folder (`cover.jpg`, `folder.jpg` or `front.jpg`), otherwise Cover Art Archive
(found through MusicBrainz), otherwise iTunes.

## Photo libraries

The scanner reads JPEG, PNG, HEIC, WebP, GIF, TIFF and BMP files. A photo's
album is its folder, relative to the library folder; a photo at the top level
has none, and moving a file to another folder moves it to that album at the
next scan. The date taken and the camera model come from the EXIF data of JPEG
files; the other formats are listed without them. Thumbnails are resized on the
server and kept in the transcoding cache.

## Collections

**Collections** gathers titles under one name, for every account. There are
three kinds:

- **TMDB Collections**: the sagas, filled in on their own when TMDB places a
  film in one. **Repair sagas** (above) catches films that missed theirs.
- **New collection**: a list an administrator fills by hand, with **Add to
  collection** on a title or on a selection, and puts in order.
- **New smart collection**: rules on **Genre**, **Year**, **Type**, **Rating ≥**
  and **Library**, which a title must all meet. Its content is worked out each
  time it is opened, so new titles appear without doing anything.

Only administrators create and edit collections. Anyone can browse them, and
**Download collection** on the web gets the original files as one ZIP (up to
1000 titles), leaving out what the account's library access or age limit hides.

## Metadata keys

Evey comes with a TMDB key, so metadata works with no setup. Other sources
are optional. To use them, you get a key (a kind of password) from that
service and paste it in **Admin → Server Config → API Keys**. A key set there
wins over the same key given in the environment (see
[Environment: libraries and metadata](../environment/libraries.md)).

| Key | Adds |
| --- | --- |
| TMDB (your own) | Your own request quota instead of the shared one. |
| OMDb | A second source for films TMDB knows little about. |
| OpenSubtitles | Searching and downloading subtitles a file does not carry, through the server API (the apps do not offer it yet). See [Subtitles](../playback/subtitles.md). |
| TheIntroDB | Intro, recap and credits timings from a community database: 500 lookups a day with a key instead of 100 without. |

## Intro, recap and credits

Evey finds the intro, the recap and the credits of episodes and films, so
the players can offer to skip them. The timings come from community
databases (TheIntroDB, then IntroDB) when they know the title. Otherwise,
the server works them out by analysing the files. An administrator can
adjust them by hand for a title, or run the detection again.

The server's own detection reads, in order:

- the file's chapters, when one names the intro. An **Intro**
  chapter that opens the file is taken as the recap when the season's sound
  places the intro after it;
- the sound the episodes of a season share: the music of an intro comes back
  from one episode to the next;
- the title card the episodes of a season share, for an episode the sound
  could not place. A card other series also show, such as a channel's, does
  not count.

Players show **Skip Intro**, **Skip Recap** and **Skip Credits** buttons by
default. **Auto-skip intros** (**Admin → Server Config → Libraries**, off
by default) makes every player skip them on its own.

<!-- sources
add library: frontend/apps/web/src/features/admin/LibraryForm.tsx (name, type, paths, realtime monitoring on by default) ; i18n admin.libraries.addLibrary, tvShows, paths, enterCustomPath, addPath, createLibrary ; internal/domain/library/model.go NewLibrary (RealtimeMonitoring false by default) ; grpcapi/library_handler.go CreateLibrary (no scan trigger ; only watcher + feed subscribe library.created)
types: i18n admin.libraries.types.* ; internal/adapters/driven/metadata/musicbrainz_provider.go ; internal/app/music/album_art_chain.go
parser: internal/adapters/driven/filesystem/parser.go (reEditionSuffix, knownQualities, SetExtraParserTokens) ; internal/app/library/parser_config.go ApplyParserConfig ; i18n admin.serverConfig.parserTokens*
fix a title: frontend/apps/web/src/features/library/MediaDetailEdit.tsx (save, refresh, reset, rematch, identify) ; IdentifyMetadataModal.tsx ; http/admin_handler_media.go (identify search) ; internal/app/metadata/command_service_overrides.go SetOverride, ResetItemMetadata (overrides, artwork, persons, Catalog=nil, children) ; command_service_refresh.go RefreshItemMetadata ; i18n media.detail.editMetadata, identify.*, tmdbId, imdbId, idChangedWarning, refreshMetadata, resetMetadata, rematchMetadata, rematchConfirm
per library: i18n admin.libraries.matchOrphans, refreshMetadata, relinkCollections (+Tooltip) ; internal/app/metadata/relink_collections.go
scans: internal/app/library/command_service.go StartPeriodicScan (startup pass, ticker, runScanPass) ; scan_service.go playbackScanBackoff 15m, watchedScanInterval 1h, shouldScanNow ; cmd/evey/wire_events.go (library.periodic_scan_interval, all libraries) ; internal/config/config.go EVEY_LIBRARY_PERIODIC_SCAN_INTERVAL 2m ; i18n admin.serverSettings.periodicScanInterval, restartHint, libraryWatcher ; admin.libraries.scan, scanning, scanPartial, schedule, presets.* ; routes/_auth/admin/libraries.lazy.tsx PRESET_SCHEDULES ; internal/app/library/scheduler.go
files being copied, empty files: internal/app/library/scan_service.go - splitSettled, holdsNothing ; command_service.go DefaultFileSettle ; orphan_pruner.go Prune ; internal/adapters/driven/filesystem/scanner.go (Empty)
watcher: internal/app/library/watcher.go Start (RealtimeMonitoring && Enabled) ; watcher_probe.go probeOnce, UnhealthyLibraries (network share blind spot) ; cmd/evey/wire_helpers.go (WatcherEnabled) ; command_service.go WithWatchHealth
music: internal/adapters/driven/filesystem/music_scanner.go (audioExts) ; internal/app/music/command_service.go - parseTrack (AlbumFolder = parent dir, title fallback) ; postgres/music_track_repo.go - GetAlbums GROUP BY album_folder, mode() display_album, ORDER BY disk_number, track_number ; GetArtists COALESCE(album_artist, artist)
album art order: internal/app/music/album_art_folder.go (folderCoverNames, embedded wins) ; cmd/evey/wire_services.go (musicbrainz then itunes)
photos: internal/adapters/driven/filesystem/photo_scanner.go (imageExts) ; internal/app/photo/command_service.go - albumOf, processOnePhoto (EXIF JPEG only) ; http/photo_handler.go - serveTranscoded (cache photos/)
collections: internal/domain/library/model.go Collection (TmdbID, Rules), MaxCollectionItems 1000 ; internal/adapters/driven/postgres/collection_repo.go (genre, type, year, library_id, rating_gte, AND) ; internal/app/collection/query_service.go GetItems ; interceptors/rbac.go CollectionService ; http/collection_handler.go (library access + parental filter) ; i18n media.collections.*, media.library.addToCollection, media.playlist.field*
keys: i18n admin.serverConfig.apiKeys.* ; admin.serverConfig.introProvidersTidbAuthed ; cmd/evey/wire_infra.go resolveAPIKeyWithBuiltin
opensubtitles: internal/app/subtitle/service.go
intro providers: docs/adr/0011-intro-detection-providers.md ; i18n admin.serverSettings.introAutoSkip
labels: i18n admin.libraries.scan, createLibrary, addPath ; media.detail refreshMetadata, resetMetadata, rematchMetadata ; media identify openButton, useThis
-->
