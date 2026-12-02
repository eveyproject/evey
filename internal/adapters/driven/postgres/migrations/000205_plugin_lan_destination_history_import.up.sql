-- The servers of the administrator's network a plugin may reach, one row per
-- "source". Kept out of plugins.config and plugins.external_fetch on purpose:
-- a plugin reads and writes its own config, and the public plugin list
-- carries external_fetch. These rows are written by the administrator alone
-- and go with the plugin.
CREATE TABLE IF NOT EXISTS plugin_lan_destinations (
    plugin_id   TEXT NOT NULL REFERENCES plugins(id) ON DELETE CASCADE,
    -- The source id the plugin and the admin API name it by ("src-" + hex).
    id          TEXT NOT NULL CHECK (id <> '' AND length(id) <= 64),
    -- The administrator's name for it, unique per plugin whatever the case.
    label       TEXT NOT NULL DEFAULT '' CHECK (length(label) <= 80),
    -- What the server is ("jellyfin", "plex"); empty: the plugin finds out.
    server_kind TEXT NOT NULL DEFAULT '' CHECK (server_kind ~ '^[a-z0-9_-]{0,32}$'),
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
    granted_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (plugin_id, id)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_plugin_lan_destinations_label
    ON plugin_lan_destinations (plugin_id, lower(label));

-- Which Evey profile each user of a source server goes to. Revoking the
-- source forgets its mapping.
CREATE TABLE IF NOT EXISTS plugin_history_user_map (
    plugin_id        TEXT NOT NULL REFERENCES plugins(id) ON DELETE CASCADE,
    source_id        TEXT NOT NULL,
    source_user_id   TEXT NOT NULL,
    source_user_name TEXT NOT NULL DEFAULT '',
    user_id          TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    profile_id       TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    PRIMARY KEY (plugin_id, source_id, source_user_id),
    FOREIGN KEY (plugin_id, source_id) REFERENCES plugin_lan_destinations(plugin_id, id) ON DELETE CASCADE
);

-- The report of the last history import of each source.
CREATE TABLE IF NOT EXISTS plugin_history_import_reports (
    plugin_id   TEXT NOT NULL REFERENCES plugins(id) ON DELETE CASCADE,
    source_id   TEXT NOT NULL,
    started_at  TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ NOT NULL,
    report      JSONB NOT NULL,
    PRIMARY KEY (plugin_id, source_id),
    FOREIGN KEY (plugin_id, source_id) REFERENCES plugin_lan_destinations(plugin_id, id) ON DELETE CASCADE
);
