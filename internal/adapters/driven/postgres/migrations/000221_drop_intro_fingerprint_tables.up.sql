-- The fingerprints live in /data/fingerprints since 0.1.8, which moved the rows
-- there at boot. Rows of an older version are computed again when needed.
DROP TABLE IF EXISTS intro_audio_fingerprint_cache;
DROP TABLE IF EXISTS intro_fingerprint_cache;
