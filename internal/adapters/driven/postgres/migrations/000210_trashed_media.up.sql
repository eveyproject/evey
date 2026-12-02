-- What Evey knows of each file it moved to a library trash. The media item
-- row goes when the file does, so the title, the reason and the poster would
-- be lost without it. One row per trashed file, gone when the file is
-- restored or deleted for good.
CREATE TABLE IF NOT EXISTS trashed_media (
    -- Where the file is now, inside <library root>/.evey-trash.
    trashed_path   TEXT PRIMARY KEY,
    library_id     TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    original_path  TEXT NOT NULL DEFAULT '',
    -- The item the file belonged to: its row no longer exists.
    media_item_id  TEXT NOT NULL DEFAULT '',
    item_type      TEXT NOT NULL DEFAULT '' CHECK (item_type IN ('', 'movie', 'episode')),
    title          TEXT NOT NULL DEFAULT '',
    year           INT NOT NULL DEFAULT 0,
    -- For an episode.
    series_title   TEXT NOT NULL DEFAULT '',
    season         INT NOT NULL DEFAULT 0,
    episode        INT NOT NULL DEFAULT 0,
    -- The film's ids, or the series' for an episode.
    tmdb_id        INT NOT NULL DEFAULT 0,
    imdb_id        TEXT NOT NULL DEFAULT '',
    reason         TEXT NOT NULL DEFAULT '' CHECK (reason IN ('', 'duplicate', 'duplicate_episode', 'manual')),
    -- The file kept instead, for the duplicate reasons.
    kept_path      TEXT NOT NULL DEFAULT '',
    trashed_by_id  TEXT NOT NULL DEFAULT '',
    trashed_by     TEXT NOT NULL DEFAULT '',
    plugin_id      TEXT NOT NULL DEFAULT '',
    -- A copy of the poster under the server's data folder, else the address
    -- the provider serves it at.
    poster_path    TEXT NOT NULL DEFAULT '',
    poster_url     TEXT NOT NULL DEFAULT '',
    trashed_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
