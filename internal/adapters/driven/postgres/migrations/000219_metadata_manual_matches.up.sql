-- The titles an administrator identified by hand. A forced re-match of the
-- whole library searches every title again, and undid those choices: nothing
-- told them from an automatic match. A table of its own rather than a column
-- of media_items: a scan writes the whole row back from a copy read earlier.
CREATE TABLE IF NOT EXISTS metadata_manual_matches (
    media_item_id TEXT PRIMARY KEY REFERENCES media_items(id) ON DELETE CASCADE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
