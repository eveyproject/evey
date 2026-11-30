-- Automations: when an Evey event happens, the server sends a request to one
-- of the administrator's tools, on the internet or on the local network.
CREATE TABLE IF NOT EXISTS automations (
    id                TEXT PRIMARY KEY,
    name              TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    enabled           BOOLEAN NOT NULL DEFAULT TRUE,
    trigger_event     TEXT NOT NULL,
    filter_media_type TEXT NOT NULL DEFAULT '',
    filter_library_id TEXT NOT NULL DEFAULT '',
    filter_user_id    TEXT NOT NULL DEFAULT '',
    action_kind       TEXT NOT NULL CHECK (action_kind IN ('webhook', 'http')),
    method            TEXT NOT NULL DEFAULT 'POST',
    scheme            TEXT NOT NULL CHECK (scheme IN ('http', 'https')),
    host              TEXT NOT NULL,
    port              INT  NOT NULL CHECK (port BETWEEN 1 AND 65535),
    path_template     TEXT NOT NULL DEFAULT '/',
    -- public: re-resolved and SSRF-guarded at each connection; lan: the
    -- address confirmed at the save is the only one dialed (pinned_ip), or a
    -- name Docker's own DNS answers (dynamic_dns), each answer checked.
    network           TEXT NOT NULL CHECK (network IN ('public', 'lan')),
    pinned_ip         TEXT NOT NULL DEFAULT '',
    dynamic_dns       BOOLEAN NOT NULL DEFAULT FALSE,
    cert_sha256       TEXT NOT NULL DEFAULT '',
    headers           JSONB NOT NULL DEFAULT '{}',
    body_template     TEXT NOT NULL DEFAULT '',
    inject_mode       TEXT NOT NULL DEFAULT 'none' CHECK (inject_mode IN ('none', 'header', 'query')),
    inject_name       TEXT NOT NULL DEFAULT '',
    inject_template   TEXT NOT NULL DEFAULT '{key}',
    -- Encrypted: the HMAC secret of a webhook action, the key of a request action.
    secret            TEXT NOT NULL DEFAULT '',
    created_by        TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One row per send: the status code, never the response body.
CREATE TABLE IF NOT EXISTS automation_deliveries (
    id            TEXT PRIMARY KEY,
    automation_id TEXT NOT NULL REFERENCES automations(id) ON DELETE CASCADE,
    event         TEXT NOT NULL,
    request_id    TEXT NOT NULL DEFAULT '',
    test          BOOLEAN NOT NULL DEFAULT FALSE,
    status_code   INT NOT NULL DEFAULT 0,
    error         TEXT NOT NULL DEFAULT '',
    sent_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_automation_deliveries_automation
    ON automation_deliveries (automation_id, sent_at DESC);

-- What became of a request: the automation it was last sent to, and the
-- library item that fulfilled it.
ALTER TABLE media_requests
    ADD COLUMN IF NOT EXISTS automation_id          TEXT REFERENCES automations(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS automation_name        TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS automation_status_code INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS automation_error       TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS automation_sent_at     TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS available_at           TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS media_item_id          TEXT NOT NULL DEFAULT '';
