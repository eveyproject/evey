-- The one server of the administrator's network a plugin may reach. Kept out
-- of plugins.config and plugins.external_fetch on purpose: a plugin reads and
-- writes its own config, and the public plugin list carries external_fetch.
-- This row is written by the administrator alone and goes with the plugin.
CREATE TABLE IF NOT EXISTS plugin_lan_destinations (
    plugin_id   TEXT PRIMARY KEY REFERENCES plugins(id) ON DELETE CASCADE,
    scheme      TEXT NOT NULL CHECK (scheme IN ('http', 'https')),
    host        TEXT NOT NULL,
    port        INT  NOT NULL CHECK (port BETWEEN 1 AND 65535),
    -- The address confirmed at the grant. Empty for a name Docker's own DNS
    -- answers, which is resolved at each connection.
    pinned_ip   TEXT NOT NULL DEFAULT '',
    dynamic_dns BOOLEAN NOT NULL DEFAULT FALSE,
    -- HTTPS: SHA-256 of the server's public key (SPKI), hex.
    cert_sha256 TEXT NOT NULL DEFAULT '',
    inject_mode TEXT NOT NULL DEFAULT 'none' CHECK (inject_mode IN ('none', 'header', 'query')),
    inject_name TEXT NOT NULL DEFAULT '',
    -- The value sent, "{key}" standing for the key, e.g. MediaBrowser Token="{key}".
    inject_template TEXT NOT NULL DEFAULT '{key}'
        CHECK (length(inject_template) <= 256 AND inject_template LIKE '%{key}%'),
    secret      TEXT NOT NULL DEFAULT '',
    granted_by  TEXT REFERENCES users(id) ON DELETE SET NULL,
    granted_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Which Evey profile each user of an import plugin's source server goes to.
CREATE TABLE IF NOT EXISTS plugin_history_user_map (
    plugin_id        TEXT NOT NULL REFERENCES plugins(id) ON DELETE CASCADE,
    source_user_id   TEXT NOT NULL,
    source_user_name TEXT NOT NULL DEFAULT '',
    user_id          TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    profile_id       TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    PRIMARY KEY (plugin_id, source_user_id)
);

-- The report of a plugin's last history import.
CREATE TABLE IF NOT EXISTS plugin_history_import_reports (
    plugin_id   TEXT PRIMARY KEY REFERENCES plugins(id) ON DELETE CASCADE,
    started_at  TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ NOT NULL,
    report      JSONB NOT NULL
);
