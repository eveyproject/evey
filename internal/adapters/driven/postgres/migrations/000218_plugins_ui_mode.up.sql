-- A plugin may declare a slot both as a web module (frontend) and as a
-- native surface (sdui). preferred_ui is which of the two its author wants
-- drawn there ('native' or 'webview'; empty: native), rewritten by each
-- update from the manifest. ui_mode is the administrator's choice for this
-- plugin, which wins (empty: the author's choice stands); the full UPDATE of
-- a plugin update never names it, so an upgrade keeps what the admin chose.
ALTER TABLE plugins
    ADD COLUMN IF NOT EXISTS preferred_ui TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS ui_mode TEXT NOT NULL DEFAULT '';
