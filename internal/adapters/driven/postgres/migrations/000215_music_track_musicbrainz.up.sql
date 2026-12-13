-- The MusicBrainz release group and release a track is tagged with, and the
-- track and disc counts of its tags: a music request names a release group,
-- and is available once one edition of it is complete in the library.
-- musicbrainz_read marks the rows whose tags were read for these columns, so
-- the files scanned before them are read once more, tags only.
ALTER TABLE music_tracks
    ADD COLUMN IF NOT EXISTS mb_release_group_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS mb_release_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS track_total INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS disk_total INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS musicbrainz_read BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_music_tracks_mb_release_group
    ON music_tracks (mb_release_group_id) WHERE mb_release_group_id <> '';

CREATE INDEX IF NOT EXISTS idx_music_tracks_musicbrainz_unread
    ON music_tracks (library_id) WHERE NOT musicbrainz_read;
