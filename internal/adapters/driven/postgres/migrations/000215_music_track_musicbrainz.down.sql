DROP INDEX IF EXISTS idx_music_tracks_musicbrainz_unread;
DROP INDEX IF EXISTS idx_music_tracks_mb_release_group;
ALTER TABLE music_tracks
    DROP COLUMN IF EXISTS musicbrainz_read,
    DROP COLUMN IF EXISTS disk_total,
    DROP COLUMN IF EXISTS track_total,
    DROP COLUMN IF EXISTS mb_release_id,
    DROP COLUMN IF EXISTS mb_release_group_id;
