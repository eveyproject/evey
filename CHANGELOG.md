# Changelog

All notable user-facing changes to Evey are documented here. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions
follow the project's release tags. This file starts with the `beta-0.0.1`
line - earlier history lives in git.

## [Unreleased]

## [0.1.26] - 2027-01-01

Server image `eveyproject/evey:0.1.26` (also `0.1` and `latest`).

### Upgrade notes
- Three small migrations. Intro detection fingerprints still in the database
  of a version older than 0.1.8 are dropped and computed again.
- The fixes of the phone and TV apps reach the store builds (phone 0.1.7, TV
  0.2.17, and the builds of the runtime before them) in the background,
  without a store update.
- **Re-match all** remembers the titles identified by hand from this version
  on. Matches made by hand before it cannot be told from automatic ones.

### Added
- A title page of the TV app shows its synopsis, then its cast and similar
  titles, as on the web and on the phone. The browser television shows the
  synopsis too.
- On both televisions, an episode page leads to its season and to its series.
- The player of both televisions has a previous episode and a next episode
  button in its bar, around the seek buttons. They were only in the options
  menu.
- Re-matching a whole library keeps the titles an administrator identified by
  hand.
- When the mail server offers no encryption, the test e-mail and the server
  log say that the e-mail left unencrypted.

### Changed
- A phone or television that cannot read a file directly no longer makes the
  server repackage that file for every other device. Only the device that
  refused it gets the repackaged version.
- The last episode of a season leads to the first of the next season, and
  the first one back to the last of the season before, on the phone and on
  both televisions. The next and previous episode stopped at the season.
- The sentence at the top of the server settings shows the same info icon as
  the one next to each setting.
- On the media requests page of the admin, web and phone, the name of the
  requester stands out.

### Fixed
- On the TV app and the browser television, the selected element is always
  whole on screen, at every interface size. The last entry of the Libraries
  tab, among others, was selected out of view.
- On the TV app, coming back from a title page lands on the card that was
  left in a library grid, not at the top of the list.
- On the TV app, the server and sign-in forms keep the selected button in
  view once the address field is left.
- On the browser television, a playback that failed no longer moves the
  resume point when a forward key is pressed, and DOWN on the last row of a
  grid no longer slides to the end of the row.
- Double-clicking the web player to go full screen no longer selects the text
  of its controls.
- An empty file, such as a copy that never landed, is no longer a title: the
  scan gives it no entry and removes the entry it already had, so it is
  neither announced, nor listed among the recent additions, nor offered as the
  next episode. Played before the scan caught up, it says that the file cannot
  be read. Every player said that too many streams were playing, with nobody
  watching.
- Starting the server no longer deletes backups, and the latest one is always
  kept. A dump taken before a migration restores over a schema a later
  version extended.
- A copy of a file no longer takes the place of its original in the library.
  Merging two series is refused while one of their disks is unmounted.
- A metadata refresh keeps the edits and synopses written since it started. A
  season of more than 500 episodes is refreshed whole.
- Enriching a film keeps the name and order of its saga, and the rules of a
  smart collection on the type select titles again.
- A damaged file that made the parser fail no longer stops the server.
- ffmpeg failing to start under its memory cap is reported as the cap, not as
  a bad file.
- The playlist, the next episode and the playback reports describe the stream
  that is really served.
- In SyncPlay, going back to the first track moves everyone, a host that
  comes back keeps its controls, and the rooms a restart left with members
  are closed.
- On the phone, downloads, cast resume, sign-out and the music queue no longer
  lose their state. On the TV app, a track that cannot be played no longer
  stops the queue.
- Refusals, dates and ratings follow the chosen language on every client, and
  more controls are named for screen readers.
- A notification opens what it announces, and the badge counts only the rows
  shown.
- A media repair that was cancelled is no longer shown as successful in the
  admin.
- The encode calibration card of the admin updates by itself when a
  measurement that was due or running ends. It kept saying so until the page
  was reloaded.
- Changing the hardware acceleration mode while the server is measuring itself
  takes effect. The measurement in progress, made for the previous mode, was
  kept and the new mode was not measured until a restart.
- A PHP plugin that uses the gRPC library is no longer refused at install for
  a call to eval it does not make. The check read the library's `Timeval` as
  `eval`.
- A secrets key file that other accounts of the machine can read is closed
  when the server starts, with a warning, as the two other keys already were.
  A read-only file stays read-only, and a file the server cannot change is
  still used.
- Restoring from the trash refuses a copy that is still being written there.
  A half-copied film could be put back in its library.
- A track or a photo reached through a symbolic link follows the changes of
  its file. It was recorded with the size and date of the link, so a track
  tagged again or a photo edited afterwards was never read again. What a
  library already holds is corrected at its next scan without being read
  again.
- A film reached through a symbolic link gets its seek previews. It was
  recorded with the size and date of the link, so the previews were put off
  forever. A library scanned before is corrected at its next scan, and the
  film keeps its detected intro and credits without being analysed again.
- Converting to HEVC on the processor works on a machine with more than 16
  threads. The encoder refused to start there.
- A title edited while its library is being scanned keeps the edit. The scan
  could write back the text it had read before.
- Repairing the seek index in place refuses a file whose end is damaged. The
  repaired file could stop before its end. The full repair still handles it
  (mkvgo 0.79.1).
- An analysis that never ends is stopped after twelve hours instead of holding
  back the other background tasks.
- In a browser that decodes Dolby Digital in the page, such as Firefox or
  Chrome, a film no longer starts with up to three seconds of silence. The
  sound meant to cover the decoder's start was left out when the decoder was
  ready before the picture.
- On a television running Android 16, the TV app comes back by itself after a
  new interface size is chosen. It used to close and stay closed (TV 0.2.17,
  from the store).
- The frame around the selected card is whole in every horizontal row of the
  TV app. Its top and bottom edges were cut off.
- A film downloaded on an Android phone keeps its chapters, its embedded
  subtitle fonts and its tags when the phone converts its sound itself. They
  were missing from the copy (phone 0.1.7, from the store).

### Security
- The last enabled administrator can no longer lose the administrator role.
- A title added to a library is no longer announced to the profiles that
  cannot see that library.
- A restricted profile cannot change the avatar of another profile, and a
  profile cannot act on the music session of another.
- Music streaming stays inside the library folders.
- A client can set its device name through a `Grpc-Metadata-` header and
  nothing else. Any key but the ones the server stamps itself went through.
- The packages with a published advisory move to their patched versions:
  node-forge, minimatch, glob, js-yaml, ws and
  @isaacs/nonrecursive-glob-match on the npm side, the OpenTelemetry trace
  exporter (with gRPC and grpc-gateway) on the Go side.

## [0.1.25] - 2026-12-25

Server image `eveyproject/evey:0.1.25` (also `0.1` and `latest`).

### Upgrade notes
- No migration in this release.
- The phone and TV apps move to a new runtime. The server also serves this
  release to the store builds of the runtime before it (phone 0.1.5, TV
  0.2.14): they download it in the background and run it from the next start,
  without a store update. Older apps keep the code they have until they are
  updated from the store.
- Files the server had remuxed are remuxed again the next time they are
  played.
- Someone signed in to several servers in the phone or TV app may have to sign
  in once more on some of them after the app takes this release.

### Added
- A playlist of films and series plays through on every client: **Play all**,
  a play button on each row, previous and next in the player, and a series
  taken episode by episode. Playback asks whether anyone is still watching
  after three titles nobody touched.
- A Chromecast follows the playlist it was started from, even once the phone
  or the computer is asleep.
- The play queue of the web reaches the phone app, the web at phone width and
  both televisions: add a track or a whole album, reorder, remove, clear. On
  the televisions too, the queue can be saved as a playlist.
- The phone app builds and runs on iOS, from the sources: playback, downloads
  as MP4, volume above 100 % on files played directly, and code updates served
  by the instance as on Android. It is not in a store.

### Changed
- Every page and dialog of the web and of the phone app fits a phone, upright
  and on its side, the web music page and its mini player included.
- The phone and TV apps are built on Expo SDK 58.
- Stopping a session and deleting a configuration entry in the admin panel ask
  in words, with a button to confirm and one to cancel, instead of a first
  click that armed the button for four seconds.
- The card announcing what plays next shows the whole title.
- A plugin's web module is no longer held to a few frames a second: it may
  draw thirty a second at rest, on every device, so an animated one reads as
  smooth. It rests while the viewer moves instead: while the remote is in
  use on a television, as before, and now while the home scrolls on a phone.
- A television draws the native surface of a plugin left to each device
  (automatic interface mode), whatever its memory: no page in the home of a
  set. The administrator may still choose the web module on the plugin's card.
- A device that falls behind on a plugin's web module draws its native
  surface for a day the first time, and for two weeks when it happens again.
  A page scrolled out of view no longer counts as falling behind.
- The plugin's log says what each device draws for a plugin left to it, the
  web module or the native surface, why, and the app version it runs, once
  and when it changes.

### Fixed
- Adding a music track to a playlist was refused for every track.
- A title the profile has watched leaves its "recently added" row on both
  television homes, as on the web and on the phone.
- The arrow keys raise the web player's volume past 100 %, as the wheel does,
  and the phone's volume bar reads its position up to 200 %.
- On Android TV, the widget above the first row of the home is no longer cut
  at launch.
- Opus and FLAC tracks that do not declare the length of their frames keep
  their timing when a Matroska file is remuxed.
- A player that negotiates twice in a row while the server reads a file's
  keyframes is no longer told the file is busy.
- A 720p download on the phone no longer fails once every part is there: the
  film was put together, then could not be moved to the public folder. It also
  keeps its poster and the name of its series offline.
- The buttons of a playlist row can be reached with a screen reader.
- The demo builds Sintel again, from the archive Blender now serves it in.

### Security
- The phone and TV apps and the television web app keep one refresh token per
  server, and never send it to another one.
- The npm packages with a published advisory move to their patched versions:
  axios, css-what, domutils, es-toolkit, esbuild, parse5,
  postcss-selector-parser, semver, ws and zod.

## [0.1.24] - 2026-12-20

Server image `eveyproject/evey:0.1.24` (also `0.1` and `latest`).

### Upgrade notes
- Migration 000217 records which kind of push service each Web Push
  subscription goes through. Nothing to do.
- Migration 000218 adds two columns to the plugin table. Nothing to do.
- Intro detection moves to version 8: intros the server found on its own are
  detected again once, in the background, and episodes left without an
  intro get a new attempt.
- The next media-health scan reads the whole library once more, to find the
  files whose head carries null padding.

### Added
- Intro detection gets a second try on the picture: an episode the audio
  could not place is matched on the title card the other episodes of its
  season share, and the intro is set around it.
- The phone gives subtitles their own appearance settings, one tap away:
  **Subtitle style** sits under **Subtitles** in the player, and **Subtitle
  appearance** in the settings opens a screen with a preview. A typeface can
  be chosen (sans-serif, serif, monospace), kept on the device.
- Every poster on the phone and on Android TV carries the rating and the
  4K / HDR chip, as on the web: home rows, grids, genre pages and similar
  titles.
- Web Push: a subscription can say it is relayed to Apple's push service
  (`platform: "apns"` on `POST /api/v1/push/web/register`). Its messages are
  sent in a smaller record, so they fit through the relay to an iPhone.
- The API documentation covers what a complete third-party client needs,
  Web Push included.
- Android TV: a viewer with no account on the server can join a room from the
  sign-in screen, with **Watch together** and the room code, as on the web
  and on the phone. The film follows the host; Back leaves the room.
- A plugin can provide the same screen both as a web module and as a native
  interface. One of the two is shown: the one the plugin's author prefers
  (`preferred_ui` in the manifest, native when left out), unless the
  administrator chooses otherwise on the plugin's card. An app that cannot
  show the chosen one shows the other, so the web app for television
  browsers keeps the web module.
- A plugin's native interface reads and writes the same per-profile settings
  as its web module (`prefs`), so a profile keeps its choices whichever of
  the two is shown. The plugin gets a short-lived grant for the profile it is
  drawing for, and only while it answers.
- A plugin with both forms may leave the choice to each device: the web
  module is drawn where the device holds it, and the native interface on a
  device with little memory, in a browser without WebGL, or on a device that
  fell behind on the web module. The administrator can choose this
  "Automatic" mode on the plugin's card.
- **Export a diagnostic** in **Admin → System Health**, on the web and in the
  Android app: one file to attach to a bug report, with the versions, the
  host, the calibration, what the graphics card passed or failed, and the
  last playback and transcoding errors. It is shown before it leaves and
  holds no title, path, account or address; the app can also share it
  straight to a mail or chat app. ffmpeg's raw output, which can name files,
  is added only when asked for.

### Changed
- Plugins written for Node.js run on Node.js 24 in the default and `-nodejs`
  images, in place of the Node.js 20 of the Debian release.
- Android TV: the room code is shown as it is typed, and a refused code
  stays on screen so the wrong character can be found, instead of dots that
  were emptied on a refusal.
- A Web Push message too long for its record is shortened and ends with an
  ellipsis, instead of not being sent.

### Fixed
- Plugins run again on a server whose sandbox falls back to `basic` (an old
  NAS kernel, in Docker): every plugin started, but the server could not
  reach it, so none answered. A plugin running under its own uid now keeps
  its socket open to the server's group, writes its temporary files in a
  folder of its own, and can read every file of its package even when the
  zip stored one for its owner only.
- Opening a music or photo library from the **Libraries** screen no longer
  closes the phone app.
- Subtitles on the phone are sized on the picture, not on the window: held
  upright, they were several times too large. A subtitle background picked
  after **None** shows again.
- A file whose head carries null padding is no longer sent to direct play,
  where the device stopped on it before reading a track: the server remuxes
  it. **Admin → Media Health** lists it, and **Repair all** rewrites the head
  in place.
- An **Intro** chapter that opens the file is taken as the recap when the
  season's audio places the intro after it, so the real intro is offered.

### Security
- vite 7.3.8 in the web apps and dompurify 3.5, past the development server
  and template bypass advisories.

## [0.1.23] - 2026-12-15

Server image `eveyproject/evey:0.1.23` (also `0.1` and `latest`).

### Changed
- In the edit sheet of a season or an episode, identification opens on the
  series and searches by the series name: a season or an episode is
  identified through its series.

### Fixed
- A library path can be typed by hand again, in the library form and in the
  setup wizard: the field no longer turns back into the folder list on the
  first character typed. Editing a library whose path the list does not
  offer shows that path. ([#247](https://github.com/eveyproject/evey/issues/247))
- The episodes of a series known only by its IMDb id get their own titles and
  summaries: the series now finds its TMDB match through that id, instead of
  every episode being left with the series name.
- An episode that once took a film's details by mistake is looked up again
  by the daily metadata pass, and gets the episode's own details back.

## [0.1.22] - 2026-12-14

Server image `eveyproject/evey:0.1.22` (also `0.1` and `latest`).

### Upgrade notes
- Migration 000213 keeps the decoder checks the apps report in the database.
  Nothing to do.
- Migration 000214 adds a column to the plugin table. Nothing to do.
- Migration 000215 adds the MusicBrainz ids and track counts to the music
  tracks. The next scan of each music library reads once more, tags only,
  the files it scanned before.
- Migration 000216 records when a watch-together room lost its last member.
  Nothing to do.
- Intro detection moves to version 7: intros found by audio clustering or by
  picture matching are detected again once, in the background.

### Added
- A watch-together room can be joined from the profile menu on the phone and
  the television.
- The phone's administration menu gains share links and automations, as on
  the web.
- Intro detection keeps every intro a season repeats, so a season whose
  intro changes along the way gets each of its versions, and an episode that
  just misses one is matched through the episodes that carry it. The start
  and the end of a season's intro move only where most of those episodes
  agree, so an intro no longer runs onto one episode's own title card.
- Plugins can show a native interface. A plugin declares a slot under `sdui`
  in its manifest and answers a request with a small JSON document (panels,
  tables, bars, links, buttons); the web app, the phone app and the
  television app each draw it with their own components, no embedded page.
  On the television such a panel is driven with the remote like the rest of
  the app. A native panel added by a plugin update waits for an
  administrator, like a new permission.
- A native interface can show pictures and take input: an image, a short
  silent video loop behind text, layers placed by anchor, a text field and a
  list to choose from. Pictures are files of the plugin, served by the
  server and checked before they are shown (H.264 video of at most 3 MiB,
  images of at most 2 MiB); a document cannot point a client at another
  host. The television gives a background video's decoder back before a
  film starts.
- A plugin can draw its page in a profile's settings and its own panel in
  the administration as a native interface, so it can be configured from
  the television. The administration panel is drawn for administrators
  only.
- Three example plugins, `sdui-library-stats`, `sdui-watch-notes` and
  `sdui-weather` (the weather widget as a native interface, city search
  included), and two documentation pages: one for plugin authors, one for
  authors of third-party clients that want to draw these panels themselves.
- Music requests are handled like movie and series requests. An approved
  music request is handed to the designated plugin with `media_type` `music`
  and the album's MusicBrainz id in `provider_ids`; automations get a
  `musicbrainz_id` variable; request webhooks carry the type and the source
  id of every request, the MusicBrainz id for music.
- An album is recognized in the music libraries by the MusicBrainz release
  group its files are tagged with. Once one edition of it is complete, the
  search marks it already available, a request for it is refused, and an open
  request for it becomes available, which fires `media.request.available` to
  the automations and webhooks. A partial album leaves the request open.

### Fixed
- A watch-together room outlives a host whose connection went silent or who
  stepped away: it waits for them for a grace period, and a member still
  there takes over if they do not come back. The web host's play, pause and
  seek reach the guests, and a room's link still lets a guest in after they
  sign in.
- The decoder checks the phone and television apps report survive a server
  restart, so the first title a device opens afterwards is no longer decided
  without them.
- On an error the player cannot classify, the phone and the television ask
  the server once more for another way to play before showing the error.
- A home widget whose page engine died is replaced and reported, and the
  television lets it go while a film plays.
- A request's reference must match its media type: an album only carries a
  MusicBrainz id, a film or a series never does. A mismatched request is
  refused, and one stored earlier hands no id to plugins, automations or
  webhooks. Free requests are unchanged.
- A watch-together room emptied by a disconnect keeps its 15 minutes of grace
  when the room is old or the server restarted: the cleanup counts from the
  last departure, not from the room's creation.
- A host reconnecting just as a watch-together room's grace runs out keeps
  the room: it is no longer deleted, nor handed to a guest, under them.
- A plugin's native panel keeps what it showed when the plugin stops
  answering, and says so in one line; a press that did not go through says
  so too. A panel is kept for the profile it was drawn for, two quick
  presses send one action, and a panel the server refuses is no longer asked
  for again every thirty seconds.
- A plugin put to sleep on a small server answers the first screen that
  needs it: a request that arrives while it is being woken waits for it.

## [0.1.21] - 2026-12-10

Server image `eveyproject/evey:0.1.21` (also `0.1` and `latest`).

### Upgrade notes
- No migration. Transcoded audio is cut again on its next play, so a segment
  cached with the old audio timing is never served.

### Security
- Built with Go 1.27.5 and `golang.org/x/net` v0.64.0, which fix the
  advisories GO-2026-7037, 7038, 7039, 7049, 7051 and 7052 in `net/http`, HTTP/2,
  `encoding/json` and `mime/multipart`.

### Fixed
- Two files of one series with the same size and the same modification time
  no longer trade their fingerprint at every scan: neither is read as a
  replaced file, so its detected segments and its sprites stay, and no "new
  episode" notification is sent again.
- Intro detection walks a season one pass at a time. Triggers that land
  during a pass fold into a single further pass, so an episode is no longer
  decoded again and again past its attempt cap.
- An audio track that starts after the picture, the way a dub is lined up
  with a cut, now plays where the file puts it, as in every other player.
  Evey used to cancel that offset when it remuxed or transcoded the stream,
  which played such a dub early by the whole offset. **Audio sync** in the
  player still shifts the sound by hand.
- **Admin → Media Health** no longer lists a file only because an audio track
  starts after the picture: on its own that offset is how the file is meant
  to play, and the file counts as healthy. Tracks that disagree with each
  other are still reported.
- "Subtitles being prepared…" shows for a few seconds, not for the whole
  extraction.

## [0.1.20] - 2026-12-06

Server image `eveyproject/evey:0.1.20` (also `0.1` and `latest`).

### Upgrade notes
- No migration. A backup is now refused at creation when its dump goes over
  the limit a restore accepts (8 GiB by default): raise
  `EVEY_BACKUP_MAX_DUMP_GB` on a larger database.
- The phone build 0.1.5 and the TV build 0.2.14 are not announced to the
  apps yet: the server keeps advertising 0.1.4 and 0.2.13 until the stores
  have published them, so no one is sent to a store page that does not
  offer the build.

### Added
- Dolby Vision profile 7 is served converted to profile 8.1, without
  re-encoding, to a screen that declares Dolby Vision. The Android TV and
  phone apps declare it from what the display reports; when the decoder
  refuses the stream, the app asks once for the HDR10 base layer instead.
  Every other HDR screen keeps the base layer, as before.
- An admin reads where a title lives on disk: the folder of a series or a
  season with the file of each episode, and the whole path of a file, in
  the page and in the metadata editor, on the web and the phone app.
- The certificate app updates are signed with is checked on every CI run: a
  warning 60 days before it expires, a failure at 30.
  `make client-update-cert-renew` issues the next one on the machine that
  holds the root key and replaces the CI secrets.
- `EVEY_BACKUP_MAX_DUMP_GB` sets the largest database dump a backup may
  hold, for creation and for restore alike.

### Fixed
- Safari and the Apple players read a copied stream again: every segment
  packaged without re-encoding was refused, its `mdat` header written in
  the 64-bit form (mkvgo v0.74.0, then v0.75.0).
- App updates served by an instance were refused by every store build: the
  release build dropped the record of the commit the app was made from, and
  the app then checked certificates against a date no certificate reaches.
  The record is now kept, a build without it dates itself by its built-in
  code, and nothing short of a bad signature refuses an update for good. The
  fix needs the phone build 0.1.5 and the TV build 0.2.14 (runtimes
  `mobile-2` and `tv-2`); earlier store builds keep the code they have.
- TV player: while "Skip intro", "Skip credits" or the next-episode card is
  on screen, left and right move to these buttons instead of seeking, and OK
  on the card no longer pauses the film as well. A long press still seeks.
- Phone and TV apps: a 5.1 soundtrack played through stereo came out 7.6 dB
  too quiet, the downmix dividing every channel by their sum. That level is
  given back, with a limiter for the rare peak. On the phone the volume bar
  now goes to 400% (+12 dB) instead of 200%, and the figure shown above 100%
  is the gain applied. Both need the phone build 0.1.5 and the TV build
  0.2.14.
- TV in a browser (`/tv`): HEVC and HDR are recognised on browsers that only
  answer a full codec name or report HDR for their video plane, so a file the
  television plays is no longer re-encoded. The pointer hides while the
  remote drives.
- Web: opening `/login` on the demo, or with a session already stored, goes
  to the home page, and a fresh instance goes to the setup page; the
  redirect was swallowed and the login form shown instead.
- Two screens playing the same title on one profile no longer mix their
  playback reports in the admin stream panel: what was served and what was
  played is written on the session of the screen it came from. Two screens
  behind one address stay unattributed.
- Backups: a restore into a PostgreSQL 16 server no longer fails on a
  setting only PostgreSQL 17 knows, from the admin page and from
  `admin restore-backup`. The archive's manifest lists the tables the dump
  really holds, with or without telemetry. A file over the limit is answered
  with its size and the setting to raise instead of "invalid backup".
- Automations: an event received while the server is stopping is still
  written to the durable queue.

## [0.1.19] - 2026-12-04

Server image `eveyproject/evey:0.1.19` (also `0.1` and `latest`).

### Upgrade notes
- Migration 000212, applied at boot. A one-time re-probe of the video
  streams follows, to read the HEVC tier of each file.

### Added
- Front plugins are held to a budget for as long as they are shown: 6 frames
  per second and 10% of the time on TV, 15 frames per second and 25% on
  phones and browsers. A plugin over its budget is slowed down, or frozen
  for 10 s when it takes too much time, and handed back once it stays under.
  Each change is written to the plugin's own log in the admin plugin card,
  through the new `POST /api/v1/plugins/{id}/client-report`.
- TV home widgets with controls take the remote focus, ring the active
  control and receive the remote's keys. `evey.navigate("/media/<id>")`
  opens a title's page on TV.
- Share links carry the shared title (`media_title`), read in one batch.

### Changed
- Dolby Vision profile 7 over an HDR10 base layer is served as that base
  layer, copied instead of re-encoded, when the packager can run it. The
  stream panel shows it in its video section.
- Copied video segments follow a byte budget: a heavy file gets shorter
  segments, down to 2 s, a light one keeps 6 s.
- On TV, the first home row shows in full under the widgets, and the
  remote's frame hold also pauses the widgets' CSS and Web Animations.

### Fixed
- HEVC copies announce the tier the file really uses instead of always the
  main tier.
- The resume nudge counts only time spent paused, so a slow seek no longer
  loops on a seek in place.
- Bitmap subtitles (PGS, VobSub, DVB) of a Matroska file renamed with
  another extension are served; the file is recognised by its content.
- Automations: a filled-in path refuses `.` and `..` segments, and a
  form-encoded body encodes each value, so a media title can no longer add
  a field or climb a directory.
- A plugin's config write no longer erases an administrator's save landing
  at the same moment.
- Trash: an item a concurrent scan already removed counts as moved, without
  a false "Could not move" notification.
- Catalog: a series or collection its source fails on is retried a day
  later instead of blocking the rest of the queue.
- Demo: a visitor refused for capacity no longer stops another visitor's
  encoder.
- Playback quality: on the ffmpeg path, a session reports its audio as
  transcoded when it is not copied.
- Cast: warming up the next episode follows the same plan as the other
  warm-ups.
- A slow database no longer delays the first segment of every viewer.
- Frontend build tooling raised past published advisories (cross-spawn, ws,
  minimatch, glob, terser, node-forge).

## [0.1.18] - 2026-12-02

Server image `eveyproject/evey:0.1.18` (also `0.1` and `latest`).

### Upgrade notes
- Migrations 000204 to 000211, applied at boot.
- The secrets the server keeps in its database are encrypted at the first
  boot of this version, under a master key created in `keys/secrets.key` of
  the data folder. That file is not in the database nor in its backups: copy
  it along with them, or the secrets have to be typed again after a restore.
  See `docs/backups.md`.
- Plugin API: six fields are deprecated (see Changed). Plugins that use them
  keep working unchanged.

### Added
- Automations (Admin → Automations): an Evey event, a finished scan or an
  approved media request for instance, sends a request to one of the
  administrator's tools, on the internet or on the local network. The form
  picks the event and optional filters (media type, library, user), and the
  action: an HTTP request written by hand with variables, or a signed Evey
  webhook. **Simulate** shows the request as it would leave without sending
  it, **Test** sends a synthetic event once, and **History** lists each send.
  Sends go through a durable queue that never repeats one the tool may have
  received: such a send is shown **Uncertain** for the administrator to
  decide. Plugins are refused the same addresses. See
  `docs/administration/automations.md`.
- Media requests: an approved request can be handed to a plugin the
  administrator designates (Media Requests, Plugin tab), which passes it on
  to a tool such as Radarr or Sonarr and reports its progress (queued,
  searching, downloading, imported, failed) with the new HostService call
  `UpdateRequestStatus`. A hand-over that may have reached the plugin is
  never repeated on its own: the administrator sends it again or marks it
  received. The requester sees the progress on web, mobile and TV. The
  plugin learns an opaque reference to the requester, never a name or a user
  id. An example plugin lives in `examples/plugins/request-fulfiller-example`.
- Playback quality per session: `GET /api/v1/admin/qoe/sessions` and
  `GET /api/v1/admin/qoe/sessions/{id}`, for an administrator or an API key
  with the new `qoe:read` scope, give each play session with what the server
  decided and served and how it went (time to first frame, stalls, rung
  changes, failure), from startup, stall and failure marks sent by the web,
  phone and TV players. See `docs/operations/monitoring.md`.
- The streaming routes a playback client uses are a documented public API,
  held to the code by a contract test, with a walkthrough for writing a
  client in `docs/api/playback-client.md`.
- Media trash: three admin endpoints work on a list of up to 200 entries in
  one call. `POST /api/v1/admin/media/trash/preview` describes media items
  before a move (title, file, size, quality, and whether each can go to the
  trash), `POST /api/v1/admin/media/trash` moves them one after the other
  and reports each refusal, and `POST /api/v1/admin/media/trash/restore-batch`
  puts trashed files back with one scan per library. Each call writes one
  audit entry.
- Series: an administrator can merge two entries of the same series held by
  one library. `POST /api/v1/admin/media/series/merge/preview` says what
  would move, episode by episode, and `POST /api/v1/admin/media/series/merge`
  moves each episode file into the target's folder with its subtitles and
  `.nfo`, under a name the scan reads as the target's, and files the episode
  under the target's season with its watch history. Nothing is overwritten,
  an episode the target already has stays where it is, and the emptied source
  entry leaves the library. Plugins can declare the new `media.merge`
  permission.
- Media trash: Evey keeps a record of each file it moves to the trash, so
  `GET /api/v1/admin/media/trash` also gives its title, type, series, season
  and episode, catalog ids, who trashed it, and why. `POST
  /api/v1/admin/media/trash` takes a `reason` (`duplicate`,
  `duplicate_episode` or `manual`) and, per item, the media item kept
  instead. `GET /api/v1/admin/media/trash/poster?trashed_path=...&w=342`
  serves the poster the title had (the series' for an episode), 404 when
  none.
- Catalog gaps: each saga carries `posterItemId`, the first film of the saga
  the libraries hold, whose poster stands for it.
- Plugins: an `admin.nav` page granted the new `media.request` permission
  can ask Evey to request films the libraries miss with
  `evey.media.request([{ type: "movie", tmdbId }])`, 50 a call. Evey shows
  its own confirmation, from its own resolution of each film, and on yes
  creates the requests already approved in the administrator's name, so the
  automations on `media.request.approved` forward them. A film already
  requested, already held, unknown, or that could not be looked up, is left
  out with its reason, and the confirmation warns when no automation would
  forward the requests. Films only: a series is refused. The admin endpoints
  are `POST /api/v1/admin/media-requests/missing/preview` and
  `POST /api/v1/admin/media-requests/missing`.
- Plugins: each missing film of `evey.media.gaps()` carries `requestStatus`
  (`none`, `pending` or `approved`).
- Plugins: with `media.files`, a series of `evey.media.get` and
  `evey.media.list` carries `series`: the folder that holds its episode
  files, the seasons and episodes that have a file, and their total size.
- Plugins: an `admin.nav` page granted `media.trash` can list the library
  trash folders with `evey.media.trashed()` and ask to delete trashed files
  from the disk for good with `evey.media.purge(paths)` or
  `evey.media.purge({ all: true })`. Evey shows its own confirmation, from
  its own reading of the trash: the number of files, the space freed, and
  that it cannot be undone. It lists the files, the first 500 when there are
  more, and always counts all of them. The admin endpoints are
  `GET /api/v1/admin/media/trash` and `POST /api/v1/admin/media/trash/purge`.
- Plugins: the HostService call `GetMediaStreams` is served. It returns the
  video, audio and subtitle streams of a media item as probed, under the
  same access rule as `GetMediaItem`.
- Plugins: a plugin with the new `network.lan` permission may reach the
  servers of the administrator's network granted to it, a Jellyfin and a
  Plex for instance, through the new HostService call `FetchLan`. Each
  server is a source of the plugin with its own label (unique per plugin),
  server kind, address, base path and key, and `FetchLan.source_id` says
  which one; an empty `source_id` works only for a plugin with exactly one
  source. Its manifest names no host but declares the calls it makes in
  `lan_routes` (`POST /api/v3/movie`), shown to the administrator; anything
  else is refused before it leaves, and an added route waits for an
  administrator. The administrator adds each server on the plugin's page,
  types its address, confirms the address it resolves to and, over HTTPS,
  the fingerprint of its certificate's public key, which is then pinned, and
  gives the API key and how it is sent (a header or a query parameter). The
  plugin sends a path and never sees the address nor the key; a 3xx is
  returned, never followed, and a name that starts resolving elsewhere is
  refused until the administrator confirms it. Revoking a source also
  forgets its import mapping and its last report; an update that adds or
  removes a permission revokes every source (migration 000205).
- Plugins: watch history import. A plugin with the new `history.import`
  permission lists the users of another media server and hands their watch
  state to the server through the new HostService call
  `ImportWatchHistory`; the administrator maps each source user to an Evey
  user and profile on the plugin's own admin page, server by server, runs a
  simulation that writes nothing and shows, per user, the items marked
  watched, the resume positions (and how many Evey positions a more recent
  one replaces), the media not found and the skipped users, may leave a user
  out, then applies exactly what was shown. A preview expires after an hour,
  or as soon as a watch state it covers changes in Evey. Media are found by
  their file first (its path within the library, or its name and size), then
  by their ids, then by title and year, then by the name read from the file
  or folder; Evey's own identification is never changed. Running it again
  changes nothing already imported, and an import never unmarks an item.
  Everything of the import is per source: the `history.users` and
  `history.export` payloads carry `source_id` and `server_kind`, and
  `ImportWatchHistory` takes the records of the running simulation's source
  only; one simulation runs per plugin at a time, while the previews of two
  sources may wait side by side. The Switcher plugin, published on its own,
  imports from Jellyfin and Plex servers.
- Plugins: the history import lists each source user with its picture
  (PNG, JPEG, GIF or WebP, 32 KiB at most, checked by the server) and its
  audio and subtitle language settings, normalized to the codes Evey stores,
  and suggests the Evey user of the same name with its profile of that name,
  else its default profile. The preview shows the source's languages beside
  the profile's, and the administrator may apply them to the profile in the
  same transaction as the history; a profile whose languages changed since
  the simulation refuses the apply.
- Plugins: the history import also offers, per source user and each
  unchecked by default, the favorites (added, never removed), the likes
  (only where the profile has no opinion), the playlists (created or
  completed by name, in the source's order), the picture, the parental
  limits (age and blocked tags; the PIN and the kids flag are never touched)
  and the library access of the Evey user (the source's libraries matched to
  Evey's by name, else by folder name). The plugin API carries them in
  `HistoryUser`, `WatchRecord.favorite` and `rating`, and
  `ImportWatchHistory.playlists`. The preview counts a newer last watched
  date on its own and raises play counts only for titles already watched in
  Evey.
- Plugins: a manifest's `min_evey_version` is read before the rest: on an
  older server the install, an update, the update check and the start of an
  installed plugin are refused with "needs Evey X or later" instead of a
  parse error.
- Trailers: a trailer may carry a direct https link, which the web plays
  itself or opens in a new tab.
- Security: the secrets the server stores in its database (metadata provider
  keys, SMTP password, SSO client secret, push private key, secret fields of
  plugin configurations, the key of a plugin's network destination, webhook
  secrets and headers) are encrypted with AES-256-GCM under a master key
  created on first boot in `keys/secrets.key` of the data folder, outside the
  database and its backups, and out of reach of the plugins. Only the keys
  declared as secrets are encrypted, never a setting because of its name,
  and an ordinary read of one is refused. Existing values are encrypted at
  the next boot. A missing or unreadable master key never stops the server:
  the secrets it cannot decrypt are listed on the admin dashboard as to be
  typed again (`EVEY_SECRETS_KEY_FILE`).

### Changed
- Remux: a file whose audio tracks cannot all be repackaged as they are (an
  AAC beside a TrueHD) keeps every language in its playlist. Each track is
  served on its own: MKVGo repackages those the player decodes as they are,
  FFmpeg converts the others only once one is selected, and switching
  language no longer restarts the video. Before, such a file was served with
  the selected track alone. MKVGo also repackages Opus for a player that
  accepts it in a stream.
- A profile's audio and subtitle languages live in one place every player
  reads (migration 000206).
- Background analysis yields to an encode, and to a viewer only while a
  disk is saturated, instead of to every viewer whatever the load.
- The automation form names each trigger in the administrator's language,
  shows a starter body, lines its fields up and opens in a wider window; a
  text variable written as a JSON value brings its own quotes.
- Plugins: `evey.media.trash` takes up to 200 ids a call and
  `evey.media.restore` up to 200 paths, up from 50. The trash confirmation
  heads its list with the number of files and their total size, and the
  list scrolls. Only one confirmation is open at a time, a trash, a purge or
  a request.
- Plugins: a confirmation Evey shows for a plugin (trash, purge, request)
  names the plugin that asks, as Evey lists it. Its confirm button is enabled
  about a second after the dialog opens, and after a no the same plugin
  cannot open a confirmation for two seconds. Leaving the page while a
  confirmed action runs no longer answers `cancelled`: the promise resolves
  with the real result.
- Plugins: `evey.media.trash` and `evey.media.restore` cost two requests and
  one request for a whole list, down from two and one per item. An item that
  cannot go to the trash is shown greyed in the confirmation with the reason
  and comes back in `failed`.
- Plugins: the plugin API adds fields that use only types every language
  reads the same way (strings, `int32`, `double`, booleans, messages, lists
  and string maps). An event's payload arrives as a JSON object in
  `payload_json` and its date as an RFC 3339 string in `occurred_at`; a
  plugin answers in a typed field (`metadata` for `metadata.request`,
  `history_users` and `history_export` for the history import) or, for
  another event, with a JSON object in `result_json`, and `EmitEvent` takes
  `payload_json`. A `result_json` or `payload_json` that is not a JSON
  object is refused with an error naming the field. A media item carries
  `extra_fields_json` and a media stream `bitrate_bps` (`int32`); a watch
  record carries its date as an RFC 3339 string, its position and duration
  as `int32`, and its files.
- Plugins: six fields are deprecated, each with its replacement:
  `EventNotification.payload` and `timestamp`, `EventResponse.result`,
  `EmitEventRequest.payload`, `MediaItem.extra_fields` and
  `MediaStream.bitrate`. They are not removed: Evey still fills them for
  every plugin beside the new fields and still reads them from a plugin
  that sends them. A plugin that sends one is logged once per start and its
  card shows a **Deprecated API** badge while it runs.
- Plugins: the network destination of a plugin offers the explicit server
  type *Jellyfin (ApiKey query parameter, fallback)*, for a Jellyfin behind
  a proxy that drops the Authorization header. Evey never switches to it on
  its own.
- Plugins: `Fetch` drops the forwarding headers a plugin sets
  (`X-Forwarded-*`, `Forwarded`, `X-Real-IP`, `Via` and the header the
  server reads the client's address from), as `FetchLan` does.
- Plugins: installing, updating, uninstalling, enabling and disabling a
  plugin, and saving its configuration, are written to the audit log; a
  configuration change records the keys changed, never their values.
- Plugins: uploading a plugin version already installed, or an older one,
  answers 409 with a stable error code.

### Fixed
- Web player: a fatal media error is recovered twice, then shown, instead of
  looping; a codec the browser cannot decode fails at once.
- Web player: fullscreen holds when the next episode starts.
- Players: a plugin list or module that fails to load is no longer written
  over the video, and a failed plugin list is asked for again until it
  answers.
- Intro detection: the time budget of an episode no longer runs while
  playback holds the decode suspended, and a run it cut short no longer
  marks the episode as having no intro.
- A paused direct-play viewer no longer holds background work off: a viewer
  counts as playing while its bytes keep leaving, not while its request
  stays open.
- A relaunch refused for capacity takes back the encoder its own profile's
  previous player left on the same title.
- Phone and TV apps: the first playback after a cold start declares what
  the audio output takes, without waiting for the decoder check.
- Trailers: YouTube and Vimeo trailers are no longer blocked by the content
  security policy.
- Metadata: a new series is searched once, its own enrichment joining the
  run its seasons and episodes share.
- Subtitles: a PGS track read from a stale subtitle index falls back to
  reading the file, as VobSub and DVB already did, and a picture subtitle
  sidecar is read at the server's pace while a stream is served.
- Two updates of one item crossing each other no longer mix their trailer
  lists.
- A server-side timeout on a live request is logged and answered as a
  fault, not as the client going away.
- Plugins: a name without a dot is taken for a container only when Docker's
  own DNS names it on the server's network, and that address alone is
  dialed.
- Plugins: a plugin poster is fetched resized, as WebP and without cookies,
  so an artwork redirected to the provider's CDN reaches the plugin.
- Plugins: a plugin's admin page fills the window and scrolls itself. It
  used to stop at the height of a home widget and scroll inside the page
  that was already scrolling.
- Plugins: `Fetch` accepted a URL carrying credentials (`user:pass@host`),
  on the first request and on a redirect; it is refused now, and so is a
  call from a plugin the administrator disabled.
- Plugins: a field a plugin update makes secret is encrypted by the update
  itself.

## [0.1.17] - 2026-11-27

Server image `eveyproject/evey:0.1.17` (also `0.1` and `latest`).

### Upgrade notes
- No migration.
- The compose file publishes its ports on IPv4 only (`0.0.0.0:9091:9091`).
  An existing install keeps working as it is; change its `ports` line to
  close the gap described under Fixed. See "Docker and IPv6" in the remote
  access guide to keep IPv6.

### Added
- Plugins: the catalog gaps and the public media items carry the TMDB and IMDb
  ids, and the bridge's `evey.openExternal(url)` opens their public pages
  (https TMDB and IMDb only, on a click, web only) in a new tab.

### Fixed
- Remote access: behind Docker, a client reaching the published port over IPv6
  arrived with the bridge gateway's address, which sits in the default local
  networks, so it passed as local: remote access turned off and the remote
  bitrate cap did not hold for it. The compose now publishes its ports on IPv4
  only, and the server logs a warning and the admin's remote access page
  shows one when requests come from its own gateway. Such requests are still
  let through, since the host itself arrives the same way.
- Playback: an audio track copied after a seek started on the keyframe before
  the target, so the sound ran a second or two behind the picture, and that
  offset stayed in the cache. The copy now starts on its target and the copies
  cached before are dropped.
- Admin now playing: in a browser on Android, the web player's hidden Cast
  element loads the first audio track, and the panel then showed that track
  as served while the viewer heard the one picked. What the player itself was
  just sent now wins over bytes fetched under a Cast token.
- Demo: the bell's "mark all read" is greyed like the one on the
  notifications page.
- Web player: leaving the player (the close button, Escape or the browser's
  back button) opened a second play session that was stopped at once, so the
  administrator counted two plays for one. One viewing is one session again.
- Next episode: the warm-up sent near the end of an episode started a remux
  nobody read when the next episode plays as a file or straight off the file
  through the packager. It now runs only where a first segment has to be made,
  for what the device plays, and on the rung the player opens on. The
  television app sends it too.

## [0.1.16] - 2026-11-26

Server image `eveyproject/evey:0.1.16` (also `0.1` and `latest`).

### Upgrade notes
- Migrations 000201 and 000202, applied at boot.

### Added
- Missing episodes and saga films: the server learns from TMDB what each
  series and saga contains (one call per series for up to 20 seasons, one per
  saga, at most one every half second, renewed weekly) and stores it
  (migration 000201). `GET /api/v1/public/catalog-gaps` and the plugin bridge
  `evey.media.gaps()` (permission `media.gaps`, administrators only) list the
  aired episodes and released films a library lacks; a series TMDB does not
  know is read from the holes in its own numbering. Plugins never call TMDB.

### Changed
- Demo: the demo's own plugins update on their own: the hourly check takes a
  held release when it is signed by the project key, since no visitor can
  approve one.
- Media trash: a move that has to copy the file to another disk runs in the
  background. The request answers at once with `pending`, one copy runs at a
  time, and the administrators get a notification when it is done or why the
  file stayed (`media_trashed`, `media_trash_failed`, also offered in the
  webhook form). The audit entry no longer depends on the page staying open.

### Fixed
- Server: a request sent without a body that took more than 30 seconds (a
  move to the trash copying a large film across disks) cut its own
  connection's context, and behind a reverse proxy that connection went back
  to the shared pool: every API call of every client that reused it was
  refused with "context canceled" for minutes. The body read deadline now
  applies only to requests that carry a body.
- Now playing: a film whose progress ticks were refused for more than 2
  minutes was ended by the stale sweep, and it never came back to the admin's
  now-playing list once the ticks went through again, though its progress
  kept being saved. The player's next progress tick now reopens it; a session
  stopped by its player or by an administrator stays ended (migration
  000202).

## [0.1.15] - 2026-11-25

Server image `eveyproject/evey:0.1.15` (also `0.1` and `latest`).

### Upgrade notes
- Migration 000200, applied at boot.

### Added
- Every title card shows its resolution and HDR badges: the home rows
  (Continue Watching, Recommended, Most popular, the library rows), the
  search, the favourites, a collection's titles and the episode rows, on the
  web and both televisions. Every resolution wears the same badge; HDR (or
  HLG) stands out in amber. Themes can restyle them.
- Continue Watching (web and mobile): the menu of an episode (right click,
  long press) marks its whole series watched.

### Changed
- A home collection card (web) is as wide as the other cards.
- The web card's watched button sits above the rating instead of over it.

### Fixed
- A title marked watched by hand stayed on the home's library rows. What a
  profile has watched is now decided once, on the server, for every list
  and card: a series counts once every episode is watched, and an old title
  no longer comes back after a long series is marked.
- Media trash: on pooled disks (mergerfs, unRAID) moving a file to the trash
  failed with an internal error, the trash folder having been created on
  another disk than the file. The file now crosses the way `mv` does: copied,
  checked, then removed, the original untouched until the copy is whole.

## [0.1.14] - 2026-11-25

Server image `eveyproject/evey:0.1.14` (also `0.1` and `latest`).

### Upgrade notes
- Migrations 000198 and 000199, applied at boot.

### Added
- Plugins: a `media.files` permission adds each media item's file path and
  size to what `evey.media.list` and `evey.media.get` return. The plugin
  token carries it only when the person looking is an administrator.
- Plugins: with `media.files`, each item also carries its quality
  (resolution, codecs, HDR, bit depth, bitrate, audio channels).
- Plugins: a `media.trash` permission lets an `admin.nav` page ask to move
  media files to the library trash. Evey shows its own confirmation from its
  own records; the admin endpoint `POST /api/v1/admin/media/{id}/trash`
  moves the file, its subtitles and `.nfo` to `.evey-trash` at the root of
  the library and removes the item. Nothing is deleted from the disk.
  `evey.media.restore` and `POST /api/v1/admin/media/trash/restore` undo it:
  the file goes back and the library is scanned.
- Plugins: `evey.media.list` takes a `type` and a page (`page`, `pageSize`,
  up to 500), so a plugin can read a whole library. Without them it still
  returns the first 500 items, every type mixed.
- Music (web): tracks, albums and playlists drag onto a queue beside the
  music page, to build a playlist of the moment without playing a whole
  album. The queue reorders by dragging, plays as it stands and saves as a
  playlist; the mini player's queue edits the same way. Touch screens start
  a drag with a long press.
- Music (web): a playlist is created by hand from the music page, renamed in
  place, reordered by dragging and filled from a track search.
- Music: an automatic mix can be limited to chosen styles and given a
  length. A track tagged with several genres counts for each of them.
- Shared listening (web): albums, tracks and playlists drag onto the room's
  queue, which reorders by dragging.

### Changed
- The player panel and the admin pages show what was served and what is
  decoded, as witnessed on the bytes and by the player, and name the same
  stream (migration 000199).
- The plugin pages of the admin menu sit between users and integrations,
  under Plugins, and only when one is installed.
- The web profile menu no longer lists "Manage profiles", which opened the
  same page as Settings, and its entries no longer wrap.

### Fixed
- An uploaded poster or backdrop is stored under the type every reader
  looks up, and a refusal says why (migration 000198).
- A plugin update installs over a plugin whose folder is gone instead of
  failing to move it aside.
- Mobile: Wi-Fi hardware is declared optional, so the Play Store offers the
  app to devices without it.
- An open music playlist showed only the tracks the page had already
  loaded; it now shows all of them.
- Listening history weighs on a mix genre by genre: plays of a track tagged
  "Alternative/Rock" now also favour a track tagged "Rock".

## [0.1.13] - 2026-11-24

Server image `eveyproject/evey:0.1.13` (also `0.1` and `latest`).

### Fixed
- A play session's method follows the tracks the server serves, and no
  transcode is named without a measured encode; its audio codec names the
  track served, not the file's first audio track.
- Web: the phone menu button sits inside the top bar, and the open drawer
  is no longer cut by it.

## [0.1.12] - 2026-11-24

Server image `eveyproject/evey:0.1.12` (also `0.1` and `latest`).

### Added
- The web player declares the pixel formats its browser decodes smoothly,
  and a VP9 4:2:2 or 4:4:4 source is copied to it instead of encoded.
- Demo: the login forms come filled with the public demo account.

### Fixed
- A session whose tracks both copy is recorded and shown as a remux, not a
  transcode.
- A film opened while another plays reads its own seek index and is remuxed
  instead of transcoded.
- A device socket the server refuses right after it opens backs off instead
  of retrying every second.
- Demo: every demo film plays as a remux on every client, and every visitor
  of the shared demo account gets their own streaming budget instead of one
  for the whole audience.

## [0.1.11] - 2026-11-22

Server image `eveyproject/evey:0.1.11` (also `0.1` and `latest`).

### Changed
- `/healthz` no longer names an app build, so the apps stop sending viewers
  to a store that does not have it yet.
- The TV app takes a server bundle at its next launch and no longer offers
  to reload in place.

### Fixed
- The first playback after a cold start waits for the AC3 decoder check
  instead of declaring the baseline and transcoding the audio; a launch
  probe that never answers delays one negotiation only.
- The copy master no longer advertises the low transcoded rung by default,
  which an Android player started on.
- An audio request far past what its paced session produced gets its own
  session at that position instead of waiting on the slow one.
- A seek no longer logs a false "not ready" warning for segments already
  published.
- A file the prober found no streams in is no longer owed a container check
  on every scan.
- TV: a shows library opens on its series and a movies library on its
  movies, as on web and mobile; a library grid shows its loading and its
  load error, and a shows library shuffles among its episodes.
- Plugins: the admin card of a plugin that is still starting follows it
  until it runs, and its own config panel appears without a reload.

## [0.1.10] - 2026-11-22

Server image `eveyproject/evey:0.1.10` (also `0.1` and `latest`). The app
changes below ship with the phone build 0.1.4 and the TV build 0.2.13.

### Upgrade notes
- Migration 000197, applied at boot.

### Added
- A damaged container is measured at scan and kept on the file with the
  refusals devices report, and such a file is remuxed instead of handed over
  whole. A file the phone or TV demuxer refuses is asked again as a remux of
  the same tracks instead of ending on the error screen.
- Plugins: a plugin can draw its own config panel in its admin card and save
  its server config through `evey.config.save`.
- Demo: the demo installs its plugins from their repository's signed
  release.

### Changed
- Plugins: any runtime added to the image starts a plugin (`java -jar`,
  `dotnet`), with no closed list of languages.
- The watch history lists only titles that were played, and the web page
  loads older entries as it scrolls.

### Fixed
- A B-frame video served by MKVGo carries signed composition offsets and no
  edit list, so Chrome and a DASH player present the picture on time.
- A 4:2:2 or 4:4:4 source is no longer taken for 4:2:0, and a VP9 Profile 0
  with no probed level or transfer can be copied.
- Subtitles: browser, phone and TV playback build and read the subtitle
  index the packager uses.
- Saving an item leaves its text fields alone unless they need stripping, so
  two writers sharing a file or catalog no longer race.
- Plugins: the strict sandbox mode starts plugins again, and a plugin
  installed, enabled, removed or updated from the admin panel shows on the
  same tab's home without a reload.
- A screen restored from the stored cache is fetched again behind, so a
  reload shows a plugin or a title added since.
- Demo: the server serves by default the audio track a browser plays without
  an encode, among those of the picked language.
- TV: the sign-in and server address fields move to the top of the screen
  while they are edited, clear of the keyboard, and the interface fills the
  screen again.
- Android: the release builds no longer call the edge-to-edge APIs
  deprecated by Android 15.

## [0.1.9] - 2026-11-19

Server image `eveyproject/evey:0.1.9` (also `0.1` and `latest`).

### Upgrade notes
- No migration.
- Intro detection fingerprints move out of the database to
  `/data/fingerprints`, out of the database and its backups. Going back to an
  older version recomputes them; a backup made before the update brings them
  back.

### Added
- Subtitles: VobSub and DVB tracks, and `.sup` and `.idx`/`.sub` picture
  sidecars beside a video, are decoded for the players to draw instead of
  being burnt into the picture. A bitmap subtitle the server cannot decode is
  still burnt.
- The `nodejs` and `full` images provide the gRPC client Node.js plugins
  look for under `NODE_PATH`.

### Changed
- A plugin install keeps the static analysis its preview or automatic update
  check already did on the same archive instead of reading every file twice.

### Fixed
- The profile's subtitle style wins over the device's, and a pending style
  change survives leaving the screen.
- An audio layout that was not measured is held to the profile's channel
  cap, so its variants match the master.
- Web: a lapsed stream token no longer drops the pinned rung, and a
  bandwidth step switches after the buffer instead of flushing it.
- A position still waiting to be written no longer comes back after mark as
  unwatched or clear history.
- A trickplay colour probe that did not complete is read again instead of
  painting an HDR title as SDR for the life of the file.
- An account older than the username rule still signs in and can be edited
  under the name it has.
- A profile's preferences are bounded in count, key length and value size.
- Plugins: a release that needs a newer server waits for it, told once to
  the administrators, instead of failing and being downloaded again at every
  check; a link is downloaded whatever the case of its scheme; a theme is
  always analysed as installed.
- A new series is enriched once for all its seasons and episodes.
- One playback event the database refuses no longer loses the batch it
  travelled in.
- Published images are signed again.

## [0.1.8] - 2026-11-15

Server image `eveyproject/evey:0.1.8` (also `0.1` and `latest`). The app
changes below ship with the phone build 0.1.3 and the TV build 0.2.12.

### Upgrade notes
- No migration.
- The image now carries the JavaScript of the phone and TV apps, signed by
  the project. Apps built from this release on take it from the instance
  they are connected to; earlier store builds are not affected. See
  `docs/client-updates.md`.

### Added
- The phone and TV apps take their JavaScript updates from their Evey
  instance: a fix reaches a device when its server is upgraded, without a
  store release. Updates are signed by the project and verified on the
  device, and an app never takes a release older than what it already ran.
- Profile settings (theme, language, home layout) changed on one device are
  taken up by the others within seconds.
- The subtitle appearance is saved on the profile and follows the viewer,
  with a section in the playback settings of every client.
- System health lists, per output resolution, how many video streams each
  encode budget fits.
- Plugin pages get their own section in the admin menu.

### Changed
- The video capacity counts hardware and software encodes together: a host
  with an accelerator also serves the streams its processor can take.
- The admin home feed card lines up its columns and moves plugin sections
  like any other; plugins not placed yet are listed first, newest on top.

### Fixed
- Video streams started at the same moment are no longer refused while the
  server still has room for them.
- The sync preview applies its shift to the audio track it played, on files
  where audio tracks are not numbered in a row.
- The web player keeps its volume from one episode to the next.
- A title watched once and started again shows its progress instead of the
  watched mark while it sits in the continue-watching rail.
- Plugin frames on the browser TV client receive the colours of the active
  theme.
- The per-rung hardware encoder switch is greyed while single-rung encoding
  is on, since it has no effect then.
- Dashboard charts fill their card.

## [0.1.7] - 2026-11-13

Server image `eveyproject/evey:0.1.7` (also `0.1` and `latest`).

### Upgrade notes
- The plugin signature policy now defaults to `enforce`: a plugin installs
  or updates only when it is signed by a trusted publisher. Plugins already
  installed keep running. Set `EVEY_PLUGINS_COSIGN_POLICY=warn` to keep the
  previous behaviour.
- Migration 000196 adds the Evey project's signing key to the trusted
  publishers, under **Evey project**, so the project's plugins install with
  no setup.

### Added
- The install preview offers **Trust this key** for a signed package whose
  key is not trusted yet, on the web and on the phone, so another
  publisher's plugin installs under `enforce` without pasting its key.

### Fixed
- The install preview shows the signing key's fingerprint, and tells an
  invalid signature from a missing one, on the web and on the phone.

## [0.1.6] - 2026-11-12

Server image `eveyproject/evey:0.1.6` (also `0.1` and `latest`). The phone
fixes below ship with the next app build.

### Upgrade notes
- Migrations 000194 and 000195, both additive with constant defaults
  (plugin `display_name`, and the columns a plugin follows its repository
  with).
- A plugin installed before this version follows no repository: install it
  again from its `https://github.com/<owner>/<repo>` link to get automatic
  updates.
- A plugin source given through the API is now an `https://` link or an
  uploaded archive only: plain `http://`, a redirect to `http://` and a path
  on the server are refused, and the download ignores any proxy set in the
  environment.

### Added
- Plugins follow the GitHub repository they were installed from, by its
  permanent id. Every hour a newer release installs on its own when it is
  signed by the key pinned at install and asks for nothing new (no new
  permission, capability, slot or host, no new kind of analysis warning,
  same kind and language, not a pre-release). Otherwise it is held for an
  admin, or refused when the analysis refuses the code; admins are notified
  either way. An unsigned plugin never updates on its own. The plugin card
  has an Updates section with an Automatic updates switch and Check now.
- A plugin manifest can carry a `display_name`, one string or one per
  language, which labels a theme in the picker.
- Every account and profile change lands in the audit log, refused ones
  too, with the field names and the refusal, never a value.
- Mobile: an eye on the account password fields shows what was typed.

### Fixed
- An account edit with an e-mail the server refuses answered a 500 and lost
  the password change made in the same save. Edits now name the refused
  field, are all or nothing, and a password change never depends on the
  e-mail. Mobile: one message per failed save, and autofill no longer puts
  the login in the e-mail field.
- A file with an audio track the client cannot decode next to the one it
  plays is no longer served raw: a phone direct-playing an MKV with a DTS
  track could fail at the first frame.
- A finished title played again comes back on the resume rail while short
  of its end.
- Python plugins crashed at start since their SDK stubs were generated for
  a newer protobuf than the image ships; they start again.
- A plugin update refused for its code or its source says why instead of an
  internal error.
- Security: Go 1.27.4 toolchain (GO-2026-6859 in net/http) and node-forge
  1.4.3 in the app tooling.

## [0.1.5] - 2026-11-10

Hotfix on top of 0.1.4. Server image `eveyproject/evey:0.1.5` (also `0.1`
and `latest`).

### Fixed
- Browser playback of an AC-3 or E-AC-3 track through the in-browser decoder
  spun for ever since 0.1.4: the video-only master stamped an audio re-encode
  pin on its variant URLs, the variant request then resolved another plan
  than the one the master sealed and every variant answered 410, so the
  player reloaded the master in a loop. A playback on the in-browser decoder
  no longer carries that pin. A player already open when the server is
  upgraded takes one last 410 and starts again on clean URLs.
- Android: the barcode scanner screen no longer locks the phone to portrait,
  which Google Play flagged for large screens. Ships with the next app build.
- mkvgo 0.66.2: a second metadata edit of a file whose first edit had
  outgrown the header padding was written but not seen by a full read; an
  encrypted text subtitle track is no longer listed as a WebVTT rendition.

## [0.1.4] - 2026-11-08

Server image `eveyproject/evey:0.1.4` (also `0.1` and `latest`). The
television and phone fixes below ship with the next app builds.

### Upgrade notes
- Migrations 000188 to 000193, all additive. The library is probed again
  once in the background after the upgrade so every stream gets the track
  number the file gives it (renditions pair on it from now on).
- The cast receiver artifact has to be republished with this server.
- Sources with 5.1 audio re-encoded on a multi-rung ladder get a new cache
  key: a session on one of them reloads once.

### Added
- The sign-in screen renews a session the server may still honour instead
  of asking for a password: a page load on the sign-in page with no usable
  access token asks the server first, on the web, the phone and the
  television; a sign-in from another tab sends a tab sitting on the sign-in
  page to the home.
- Mobile: the profile menu's Quick Connect entry opens the screen to type or
  scan the code another device shows, not the one that shows this phone's.
- Television: UP in the player reaches the "Join a room" button of the top
  bar, DOWN the bottom row, BACK returns to the picture; the subtitle style
  picker lays each setting out as one row.
- The television home picks up titles added while it is on screen (rows
  re-read when the notification count rises, and on return when older than a
  minute).
- Stream metadata carries whether an audio or subtitle track is a commentary,
  hearing-impaired, visual-impaired or original-language track; home cards
  carry the community rating and a blurhash. Admin settings `hls_ondemand`
  and `remux_copy` apply live to new playbacks.
- Serving observability: ffmpeg log lines are correlated with their session,
  and a first-segment latency metric ships with an example alert.

### Changed
- Playback: a title watched again resumes below its completion point; the
  media page reads the last position once the player's final report has
  landed, so BACK offers Resume instead of Play.
- People are identified by their TMDB id; homonyms are no longer merged.
  Multi-episode files take the first number, an unnumbered file under a
  season folder is an episode of that season, extras and samples are not
  episodes.
- Library roots follow one rule on create and update; system trees are
  refused. Library roots and sidecar paths are admin-only in the API;
  `/remux.mp4` is bounded by rate and production slots.
- The packager (mkvgo 0.66.1) reads an HLS window ahead as a whole on local
  disks, MP4 segments and Matroska subtitle scans alike, so a cold file comes
  off the disk in large sequential reads instead of thousands of small ones.

### Fixed
- Web: seek previews survive a hover that leaves the bar before the manifest
  arrives; the title no longer stays without previews until a reload.
- Session resilience: only a 401 from the refresh endpoint ends a session; a
  403, a 5xx or a network failure keeps it; a slow database no longer refuses
  refresh tokens; the television profile switch rotates the refresh token;
  parental unlocks are cleared on profile switch.
- Casting: `abr=floor` and `maxKbps` survive the plan as served (HLS and
  DASH), so a receiver's rescue reload gets the single low rung; the next
  episode resumes where the cast left it.
- Television: the subtitle overlay is handed the appearance the viewer chose;
  saving a theme no longer writes the old theme back from a stale profile
  cache; the profile's subtitle burn-in choice (auto / always / never) is
  obeyed by the native players; the byte cap of the native load control gives
  way to a starved player; a screen opened from outside (a link, a Cast load,
  a device command) gets the home under it so BACK has somewhere to go.
- Scan safety: a replaced file is re-probed; a file upgraded under a new name
  keeps its item (progress, favourites, playlists); orphan cleanup waits for
  files still being written; rows without streams, symlinked roots and
  transactional prune are handled; backups land atomically.
- Episode chains: gapless playback applies the same audio resync as single
  episodes, or refuses the chain.
- Transcoding: twelve divergences between what the manifest declared and what
  was served are closed; renditions are paired with the file's own track
  number instead of a name that mkvgo now numbers when duplicated.
- Media health: cues pointing past the end of a complete file (`cues-stale`)
  send the file to a reindex.
- External audit items: season-folder episodes, recursive mark-watched,
  stale sessions, provider text sanitising, portrait video tiers, dead
  artwork back-off, TMDB image ranking, login history, strict artist match.
- Calibration on a small host: the HDR sample encode declares its memory and
  is refused cleanly when the host lacks the room instead of crashing, lands
  atomically and is resolved once per bench.
- Server: a token refresh presenting no token is refused before any lookup.

### Security
- Dependencies: brotli 1.2.7 and klauspost/compress 1.20.2 (govulncheck
  findings); mkvgo 0.63.0 to 0.66.1 (field order re-probe, 32-bit bounds,
  malformed-input refusals).

## [0.1.3] - 2026-11-02

Hotfix on top of 0.1.2.

### Fixed
- Casting: a receiver that cannot decode the source (HEVC, HDR) gets a
  transcode ladder from the first master; its measured line (`maxKbps`) and
  its starvation rescue (`abr=floor`) were only applied to copy plans, so a
  television whose decoder dropped frames on the top rung reloaded on the
  floor and got the same rungs again until the receiver gave up (image gone,
  sound on). A transcoded plan is now narrowed too: the floor is its lowest
  rung, the line the highest rung it carries.

## [0.1.2] - 2026-11-02

### Changed
- Home (television, mobile): one "Resume" row, kept only after three minutes
  played, one card per series (the unfinished episode or the next one),
  ordered by latest activity; the next-up row is retired. Recommended and
  popular cards print the release year on every client.
- Library (television, mobile): the grid shows whole rows only, poster and
  title; on the television the filters scroll away with the first row, a
  selected chip carries a check mark distinct from the focus, and a summary of
  the active filters stays visible. Media action labels wrap and truncate
  inside their button. Home cards, library grid cards and side rail entries
  are memoised; covers and faces are requested at the size they are shown.

### Fixed
- Television: a token refresh answered during sleep no longer signs the viewer
  out on wake; the player buffer is sized to an eighth of the heap, the dead
  64 MiB ceiling is gone.
- Library prune guard: the confirmation is bound to a snapshot of the missing
  set (deletes only that set, lapses after ten minutes, rejected if the set
  changed); the same mass-disappearance guard covers music and photo
  libraries, and rows under none of the library's paths (a changed library
  path) instead of deleting them unguarded.
- Admin: the edit-user dialog rereads library access at every opening and
  writes it only if the admin changed it; a failed load shows a retry instead
  of a form whose Save would lift the restriction.

### Security
- Frontend dependencies patched through pnpm overrides (node-forge, seroval,
  decode-uri-component, glob, minimatch), with the regressions of the first
  pass corrected: `query-string` 9 loaded through its named-export entry on
  the phone and the television.

## [0.1.1] - 2026-11-01

### Upgrade notes
- Migration 000187 turns real-time library monitoring on for every existing
  library. Going back means restoring the pre-migration dump.
- Plugin fetch broker: an `external_fetch` entry without a port now allows 80
  and 443 only, and `host:port` that port only, on every redirect hop (a
  documented contract change).

### Added
- Metadata plugins lay their texts over TMDB, field by field, per locale: the
  administrator chooses which fields a plugin may replace, reversibly.
- Real-time library monitoring is the default and can be switched on an
  existing library; a title already out of the catalogue shows a dedicated
  "gone" screen on the four players, its library is rescanned in the
  background, and the player moves on to the next episode.
- Native players (television, phone): a playback error reaches the server
  taken apart (renderer, format verdict, decoder, mime, codecs, size, frame
  rate, bitrate, causes); every stream verdict is logged with the
  capabilities the client declared; a source that fails before the player
  screen subscribes is no longer lost.
- Web: the render watch carries Firefox's painted frame rate beside the frame
  callback count, so a cadence report tells a missed frame from a coalesced
  callback.
- Webhooks: each delivery adds `X-Evey-Timestamp` and `X-Evey-Signature-V2`
  (an HMAC over timestamp, delivery id and body) for replay protection;
  `X-Evey-Signature` is unchanged.
- Library prune guard: deletions under a root are held when too many of its
  items vanish in one pass (5 % and at least 20 by default, configurable), one
  notification per suspension, automatic resume when the ratio falls back,
  otherwise an admin confirms from a banner.

### Changed
- Television app fluid on low-memory devices: lighter lists, player
  stability; the launcher icon fits the adaptive mask.
- A source heavier than the server's whole encode capacity is refused for
  good (`source_too_heavy`) and every player drops its retry for another
  device.
- The library watcher runs its initial walk in the background with a timeout
  per root; a root that fails drops its watches and marks the library
  unhealthy; an inotify overflow triggers a rescan; mergerfs, shfs, virtiofs
  and grpcfuse count as network filesystems.
- Dependabot opens security updates only, grouped per ecosystem.

### Fixed
- Lipsync on the television for 23.976 and 29.97 sources: the audio rendition
  playlist declares the grid its segments are cut on, so sequence-mode
  players no longer run the audio early segment after segment; seek and
  teardown corrected alongside.
- An interlaced H.264 track muxed one field per block reports its field rate;
  it is now counted in frames for its level, so a 1080i stream no longer
  re-encodes for a decoder that plays it.
- Native player: a file's audio track is applied by language and title, not
  by list position (the original-language to dubbed swap).
- Player: the subtitle overlay and the skip button follow the playhead through
  a selector and re-render only when the active cue or segment changes.
- Playlist music tracks play in the music player on every client instead of
  landing on the video page; the device socket backs off instead of retrying
  every 30 seconds forever.
- The logs page stops its live tail on a refusal instead of hammering a
  refused stream; the admin menu leaves out Logs where the demo refuses them.
- HLS accounting: a resource served whole counts when its bytes leave, not
  when it is opened; a HEAD answers from its size.
- Parental control: the barrier comes first on every route; wrong PINs feed
  one lockout shared by HTTP and gRPC, growing from a minute to a day;
  loosening a PIN-guarded profile needs its current PIN; library restriction
  is an explicit flag, so a deleted library or a revoked last grant denies
  instead of granting; the Quick Connect secret stays server-side, an
  authorized code is claimed once, an expired request can no longer be
  authorized.
- Plugins: the live directory is moved aside during an upgrade and restored
  on any failed step; the boot sweep restores an interrupted swap; the fetch
  broker caps in-flight fetches and body bytes per plugin; plugin logs are
  capped at a daily byte budget; the seccomp filter refuses resource,
  scheduling and page placement syscalls aimed at another process.
- Backup restore streams the validated dump into psql, stops on a rejected
  line before it can commit, and refuses to overlap a backup or another
  restore.
- Search: a Meilisearch write waits for its task and fails when the task
  fails; a refused batch is bisected down to the refused documents; a
  document is dead-lettered after five refusals; deleting a library purges its
  documents at once; the outbox drain no longer deletes a row re-enqueued
  after it was listed.
- Transcoding: a seek the host has no encode slot for is refused at once; the
  audio orchestrator stops an evicted session outside its lock; a session
  whose ffmpeg exits on its own releases itself; the rebase pump replaces a
  published init whose moov is incomplete; segments are served under a
  sliding write deadline so a client that stops reading releases the handler.
- Webhooks: a configured header can no longer replace the signature or
  delivery headers; event deliveries get a budget that covers every retry.
- DLNA: renderer discovery trusts responders on private or link-local
  addresses only, and play refuses a media URL that is not absolute http(s).
- Smart playlist rules compile to SQL in the database adapter, with the genre
  bound safely; playlist items pointing at a removed title are purged.
- tv-web: "remember me" keeps only the username and erases a password left in
  local storage.

### Security
- go-jose 4.1.6 closes a denial of service when parsing JWKs with RSA keys.
- Frontend dependencies moved past their advisories (orval 8, vitest 4,
  vite 7, happy-dom 21, turbo 2.11), the example plugins and the end-to-end
  suite likewise.
- mkvgo 0.62.0 on the server and the offline audio decoder.

## [0.1.0] - 2026-10-24

First public release: the server image `eveyproject/evey:0.1.0` (also
`0.1` and `latest`), the Android phone app 0.1.0 and the Android TV app
0.1.0 on Google Play. Everything below is what changed since `beta-0.0.1`.

### Upgrade notes
- An install whose `EVEY_DB_PASSWORD` is still the old default `evey` now
  refuses to start; `changeme` only warns. Set a real database password
  before upgrading.

### Added
- Mobile: a banner offers the Play Store page when the server was released
  with a newer phone build (checked on start and every 6 hours against
  `/healthz`, which now names the mobile build next to the TV's). The store's
  own auto-update waits for an idle device on Wi-Fi and left a phone a month
  behind on a build with a known playback bug.
- Subtitles on MKV/MP4 playback come from the packager as segmented WebVTT
  renditions in the HLS master (copy, hybrid, wasm-audio and transcode
  masters alike), served window by window next to the video segments - the
  web player switches to them the moment a track is picked, instead of the
  whole-file extraction that took minutes on a large file. Other containers
  keep the extraction route.
- Admin: the Now Playing card and the sessions page name what actually serves
  each track - mkvgo copy, ffmpeg with its backend (software, Quick Sync,
  VAAPI, NVENC), or audio decoded by the player (ac3go) - recorded by the
  server when it renders the master playlist and kept in step with the wasm
  beacons, instead of a single "Transcode" badge.
- Media health (admin): every MKV/WebM gets one verdict - repairable here,
  your call, or for information - with acknowledgement, "Repair all" acting
  on exactly the repairable set (damaged files only with an explicit resync
  consent), and a one-click rename of a mislabelled .mkv that is really an
  MP4. Runbook in `docs/runbooks/media-health.md`.
- Capacity load test: the report names an opaque storage mount (mergerfs,
  FUSE, network) instead of guessing at disks, and a calibration taken on a
  busy host is marked provisional and redone when the box is idle.
- Mobile: volume up to 200% through the app's own audio chain (VLC-style
  preamp), with smooth steps between the device's hardware levels.
- Single-container install: the image embeds Postgres (and Meilisearch) and
  generates their secrets on first boot; the compose file needs only the
  media path, and no `.env`.
  Existing installs with their own Postgres (`EVEY_DB_HOST` set) are
  unchanged.
- TMDB metadata works out of the box: a built-in read token is seeded as the
  default; an admin's own key (panel or `EVEY_TMDB_API_KEY`) replaces it. The
  other provider keys appear in the panel from the first boot, empty.
- `scripts/evey-update.sh`: repeatable host-side update (pre-update dump,
  pull, health wait, commit check, rollback line), twin of
  `scripts/evey-rollback.sh`.
- Watch progress now keeps tracking while casting even after the browser
  closes: the server derives the position from the receiver's own fetches.
- Retention windows (audit log, server metrics, playback QoE, play-session
  history) and the transcode cache budget are editable from the admin server
  settings panel; the retention sweeps pick changes up without a restart.
- Play-session history retention (opt-in, keeps the table bounded).
- AC-3/E-AC-3 playback in browsers without native support, decoded client-side.
- Gapless multi-episode playback sessions (opt-in).
- Media requests: users can request missing titles, admins triage them.
- Built-in capacity load test (admin), synthetic viewers against the real stack.
- Picking a subtitle track that still has to be produced (a bitmap track, or a
  text track of a large MKV without a block index) no longer leaves the
  request hanging for minutes: the server answers "being prepared" with a
  retry delay computed from the extraction's real progress, and the web, TV
  and mobile players show "Subtitles are being prepared" and poll until the
  track is ready. A track this build of the packager cannot decode is
  memorised and refused at once instead of re-read on every click.
- Subtitle extraction reads the track's blocks where the file's own Cues
  point (text and bitmap tracks, on demand and in the prewarmer) whenever the
  Cues are verified complete for the track, so a large remux answers in
  seconds instead of a full read; mkvgo 0.42.0 also decodes bitmap tracks
  whose blocks were zlib-compressed without saying so (five such films in the
  dev library used to be refused).
- Admin: a notification when the subtitle cache stops writing because the
  disk is below the free-space floor shared with the transcode cache; the
  admin cache wipe now also empties the subtitle cache.
- Operators: `evey_mkvgo_walks_in_flight` and `evey_mkvgo_plan_stats{stat}`
  on /metrics expose the packager's windows being read, queued walks,
  streamed segments and fallbacks, and the subtitle tracks served from the
  Cues.

### Changed
- Webhooks: a `media.item.updated` event whose `Reason` is `file_replaced`
  now carries the file's duration before and after the replacement, in
  milliseconds, as `PreviousDurationMs` and `DurationMs` (0 when unknown: a
  file never probed, or a new file the probe could not read). The fields are
  added to the payload; none is renamed or removed, so an existing receiver
  keeps working. Other reasons send both at 0.
- Packager upgraded to mkvgo 0.42.0: media segments of an MKV are written
  from the source as they go out instead of being assembled whole in memory,
  so the server's memory no longer grows with slow viewers (a 4-film run
  settles around 200 MiB); the windows read at once are capped at one per
  CPU within a quarter of the heap limit, the rest queue. Segment timing no
  longer overlaps a frame at open-GOP boundaries and laced AAC/AC-3 without a
  DefaultDuration keeps its real frame size to the end of a film, so the
  remux cache is re-produced (format v4) and players fetch fresh segments
  (the packager version is part of every segment URL).
- Packager upgraded to mkvgo 0.43.1: a streamed segment's large spans go to
  the connection through the kernel (`sendfile`) and its small ones in packed
  writes, and the remux's first pass writes each track through a buffer; less
  server CPU per segment served, same bytes. A segment write the connection
  takes only in part now cuts the connection instead of ending a short body
  as if complete, and a remux that fails on a full disk no longer leaves temp
  files behind.
- Seek-index diagnosis moves to mkvgo 0.27: an index is judged against the
  picture's real end (sound outlasting picture is no longer a hole), holes are
  probed to say whether a rebuild, a re-encode or the source is the remedy,
  and an audio track ending before the picture is reported as such. The
  first scan after the upgrade re-diagnoses the whole library.
- Mobile and TV declare AC-3/E-AC-3/DTS/TrueHD to the server only when the
  device's audio output accepts them - a decoder alone no longer counts.
  Devices that rendered direct-played AC-3 choppily now get the audio
  transcoded; passthrough boxes are unaffected.
- Counts read correctly in the singular in all six languages ("1 result",
  "1 élément ajouté").
- API calls time out after 60 s instead of hanging on a server that never
  answers; the operations the server performs inside the request (plugin
  install, backup now, transcode-cache clear, library delete) are exempt.
- Casting reworked end to end: reliable device pairing on desktop Chrome and
  Android, resume and seek land on the exact position on both direct play and
  transcode, and cast failures are reported server-side.
- Seek in transcode playback is served natively from a complete on-demand
  manifest (no session restart) on web, mobile and TV.
- Theme contrast raised to WCAG AA on all five themes.
- Admin logs are request-scoped (request id on gRPC and HTTP log lines) and
  searchable from the admin panel.

### Fixed
- Server: a phone or tablet app older than 0.0.1-beta.76 no longer gets a
  DTS or TrueHD track in direct play - those builds declared the codecs on a
  signal Android honours on a TV only, so a DTS-only film played silent or
  stopped on a decoder error; the server now transcodes the track for them
  until the Play Store updates the app.
- Players (web, mobile, TV): resuming after a pause of a few seconds or more
  showed a frozen picture with the sound running for about three seconds
  before the video jumped ahead (the decoder had been parked and the clock
  restarted before any frame was decoded). The players now seek in place on
  such a resume so picture and sound leave together.
- Subtitles: an SRT track ripped from ASS showed its override tags in the
  text ("{\an8}Une heure."). They are stripped, and the alignment they carry
  becomes a WebVTT placement - a sign the author put at the top stays at the
  top on the web player, as it does in VLC.
- Intel Quick Sync transcodes cut their segments on the encoder's own 10 s GOP
  instead of the 3 s grid the manifest promises (the forced-IDR flag sat
  behind a probe that never ran for Intel), so a Chromecast stalled about
  20 s in and every seek landed off-grid. The flag is now always set. Clear
  the transcode cache after deploying: segments already produced keep the
  old cut.
- Sign-out ends the session of the device that signs out, not every device of
  the account (a phone signing out logged the TV and the browser out too). The
  clients also now send the sign-out with their credentials: it used to leave
  after the local session was cleared, so the server never revoked anything.
- Mobile/TV: changing the app language logged the user out about fifteen
  minutes later - the JWT refresh that followed rotated the refresh token
  server-side but never stored the new one on the device, so the next silent
  refresh replayed a dead token. Mobile settings also no longer calls an
  admin-only RPC for every user (a server warning per non-admin visit).
- Accounts: a username, email or password typed with a surrounding space (a
  phone keyboard appends one after autocomplete) was stored as-is while login
  trimmed it, so the new account could never sign in. Registration, setup,
  admin creation, rename and every password change now trim exactly like login.
- Playback: the stereo fold of a 5.1 track distorted on loud passages (the
  level makeup pushed the mix past full scale and the encoder hard-clipped it,
  audible on a tablet through a whole action climax). The fold now runs in
  float behind a look-ahead limiter, with a +3 dB makeup instead of +6 dB so
  the limiter barely works on real mixes; a source already in stereo is left
  untouched.
- Mobile: the Music tab crashed with "Rendered more hooks than during the
  previous render"; the same class was removed from the TV home banner, the
  web library page and the mobile home rows, and the lint gate now refuses
  it (including behind an eslint-disable comment).
- Mobile cast: a token refresh in the middle of a cast no longer reloads the
  receiver from the start; the sender now reports a receiver that stops
  answering (`cast_sender_stall`).
- Media health: an acknowledgement posted while a scan runs is no longer
  lost when the scan completes.
- People the metadata provider has no biography for are no longer re-fetched
  every day (negative cache, 30 days).
- Mobile home feeds panel: one save per changed row instead of one per feed,
  and no duplicate saves under StrictMode.
- Artwork is requested at display size (hero backdrops, detail posters, music
  covers) and list thumbnails keep a memory cache; a track's tag-embedded
  cover is now resized server-side too (`?w=`) instead of shipped in full.
- Player regressions: audio after deep resume, back navigation restarting the
  player, episode-change error screens on mobile, focus traps on TV.
- Library watcher: real-time monitoring survives bad files, reports its own
  liveness honestly, and stays quiet when monitoring is disabled by choice.
- Parental controls hardened across every access path (subtitles, artwork,
  search, ZIP download, metadata RPCs) and profile-management escapes closed.

### Security
- API keys: an admin's key uses the admin role only within its scopes. A
  `users:write` or `playback:write` key no longer changes another account's
  password or role, manages its profiles or stops its sessions (another
  account's profiles and sessions need `admin:write`; passwords, roles and
  invites stay sign-in only), and reading another account's play history,
  logins or profiles needs `admin:read`. Older keys created without any scope
  no longer reach the admin statistics, library schedules or plugin tokens:
  give them `admin:read` or `admin:write`.
- Stream tokens hardened (scoped, sliding TTL, revocation on user disable).
- Plugin sandbox: opaque-origin iframes, scoped tokens, per-plugin egress
  rules; installer validation tightened.
- Rate limiting extended to subtitle extraction and trickplay endpoints.

## [beta-0.0.1]

Initial public beta: library scanning and metadata enrichment, direct play /
remux / transcode playback with adaptive quality, web + mobile + TV clients,
music and photo libraries, subtitles (embedded and external), trickplay
previews, intro/credits detection, multi-profile with parental controls,
plugins, SyncPlay, Chromecast and DLNA, downloads, backups, i18n (6 locales).
