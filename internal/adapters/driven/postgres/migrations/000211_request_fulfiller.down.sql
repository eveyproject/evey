DROP TABLE IF EXISTS media_request_fulfillments;
ALTER TABLE plugin_lan_destinations DROP COLUMN IF EXISTS base_path;
ALTER TABLE plugins DROP COLUMN IF EXISTS lan_routes;
