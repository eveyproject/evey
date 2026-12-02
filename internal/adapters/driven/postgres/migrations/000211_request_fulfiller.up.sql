-- The calls a plugin may make on its LAN destination, from its manifest
-- (lan_routes): "POST /api/v3/movie". FetchLan refuses every other one.
ALTER TABLE plugins ADD COLUMN IF NOT EXISTS lan_routes JSONB;

-- The path a LAN destination's tool answers under ("/radarr" for a Radarr
-- with a URL base, or behind a proxy); '' for the root. The core puts it
-- before every path the plugin gives, and matches lan_routes after it.
ALTER TABLE plugin_lan_destinations ADD COLUMN IF NOT EXISTS base_path TEXT NOT NULL DEFAULT ''
    CHECK (length(base_path) <= 256);

-- An approved media request handed to the plugin the administrator
-- designated (capability request.fulfiller): one row per request, the
-- plugin it was entrusted to, where the hand-over stands and what the
-- plugin reported since. The request itself stays the core's.
CREATE TABLE IF NOT EXISTS media_request_fulfillments (
    request_id       TEXT PRIMARY KEY REFERENCES media_requests(id) ON DELETE CASCADE,
    -- The plugin the request was entrusted to; the only one that may report
    -- on it. Kept when the plugin goes, so nothing else inherits the request.
    plugin_id        TEXT NOT NULL,
    -- pending: to hand over; sending: handed over, no answer yet;
    -- accepted / refused: the plugin's answer; uncertain: the call may have
    -- reached the plugin and nothing came back, the administrator decides;
    -- failed: never reached the plugin; cancelled: the request was no longer
    -- approved, or the plugin no longer designated, before it was handed
    -- over; done: the title arrived.
    -- Each hand-over of the request gets the next generation; the plugin
    -- reports on "<request_id>.<generation>", so a report on a hand-over the
    -- administrator replaced never lands on the current one.
    generation       INT NOT NULL DEFAULT 1 CHECK (generation >= 1),
    state            TEXT NOT NULL CHECK (state IN ('pending', 'sending', 'accepted', 'refused', 'uncertain', 'failed', 'cancelled', 'done')),
    attempts         INT NOT NULL DEFAULT 0,
    next_attempt_at  TIMESTAMPTZ,
    external_ref     TEXT NOT NULL DEFAULT '',
    answer_message   TEXT NOT NULL DEFAULT '',
    error            TEXT NOT NULL DEFAULT '',
    -- What the plugin reported since (UpdateRequestStatus).
    progress_status  TEXT NOT NULL DEFAULT '' CHECK (progress_status IN ('', 'queued', 'searching', 'downloading', 'imported', 'failed')),
    progress         INT NOT NULL DEFAULT 0 CHECK (progress BETWEEN 0 AND 100),
    progress_message TEXT NOT NULL DEFAULT '',
    progress_at      TIMESTAMPTZ,
    sent_at          TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_media_request_fulfillments_due
    ON media_request_fulfillments (next_attempt_at) WHERE state = 'pending';
