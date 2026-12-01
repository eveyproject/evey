-- Per-session playback quality, read back by session id.
-- decisions: what the server decided each time it served a master playlist
-- for the session (copy or transcode per track, the reasons, the QoE ceiling
-- it applied), oldest first; a player's rescue reload adds one.
ALTER TABLE play_sessions ADD COLUMN IF NOT EXISTS decisions JSONB;

-- What the player reports about its own timeline: the startup time, each
-- stall with its duration, and the moment it gave up (kind 'fatal', with a
-- short error code). Goes with its session.
CREATE TABLE IF NOT EXISTS play_session_marks (
    id          BIGSERIAL PRIMARY KEY,
    session_id  TEXT NOT NULL REFERENCES play_sessions(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    duration_ms BIGINT NOT NULL,
    position_ms BIGINT NOT NULL DEFAULT 0,
    code        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_play_session_marks_session ON play_session_marks (session_id, at);
