-- A profile's audio and subtitle languages have one copy: the audio_languages
-- and subtitle_languages columns, the lists playback picks tracks by. The
-- settings pages wrote them into preferences, where playback never looked.
-- A column left empty takes the preference (the comma list, else the single
-- ISO 639-2 code older apps stored); a column already set keeps its value,
-- the one the profile showed and played. The keys then leave preferences.

WITH src AS (
    SELECT p.id,
           CASE WHEN p.preferences ? 'audio_languages' THEN p.preferences->>'audio_languages'
                ELSE COALESCE(legacy.iso1, btrim(p.preferences->>'default_audio_language')) END AS csv
    FROM profiles p
    LEFT JOIN (VALUES ('eng', 'en'), ('fre', 'fr'), ('spa', 'es'), ('ger', 'de'), ('ita', 'it'), ('por', 'pt'),
                      ('jpn', 'ja'), ('kor', 'ko'), ('chi', 'zh'), ('rus', 'ru'), ('ara', 'ar'))
           AS legacy(iso2, iso1) ON legacy.iso2 = btrim(p.preferences->>'default_audio_language')
    WHERE cardinality(p.audio_languages) = 0
      AND jsonb_typeof(p.preferences) = 'object'
      AND p.preferences ?| ARRAY['audio_languages', 'default_audio_language']
)
UPDATE profiles SET audio_languages = COALESCE((
    SELECT array_agg(code ORDER BY first_pos)
    FROM (
        SELECT btrim(part) AS code, min(pos) AS first_pos
        FROM unnest(string_to_array(COALESCE(src.csv, ''), ',')) WITH ORDINALITY AS t(part, pos)
        WHERE btrim(part) <> ''
        GROUP BY btrim(part)
    ) codes
), '{}')
FROM src
WHERE profiles.id = src.id;

WITH src AS (
    SELECT p.id,
           CASE WHEN p.preferences ? 'subtitle_languages' THEN p.preferences->>'subtitle_languages'
                ELSE COALESCE(legacy.iso1, btrim(p.preferences->>'default_subtitle_language')) END AS csv
    FROM profiles p
    LEFT JOIN (VALUES ('eng', 'en'), ('fre', 'fr'), ('spa', 'es'), ('ger', 'de'), ('ita', 'it'), ('por', 'pt'),
                      ('jpn', 'ja'), ('kor', 'ko'), ('chi', 'zh'), ('rus', 'ru'), ('ara', 'ar'))
           AS legacy(iso2, iso1) ON legacy.iso2 = btrim(p.preferences->>'default_subtitle_language')
    WHERE cardinality(p.subtitle_languages) = 0
      AND jsonb_typeof(p.preferences) = 'object'
      AND p.preferences ?| ARRAY['subtitle_languages', 'default_subtitle_language']
)
UPDATE profiles SET subtitle_languages = COALESCE((
    SELECT array_agg(code ORDER BY first_pos)
    FROM (
        SELECT btrim(part) AS code, min(pos) AS first_pos
        FROM unnest(string_to_array(COALESCE(src.csv, ''), ',')) WITH ORDINALITY AS t(part, pos)
        WHERE btrim(part) <> ''
        GROUP BY btrim(part)
    ) codes
), '{}')
FROM src
WHERE profiles.id = src.id;

UPDATE profiles
SET preferences = preferences - 'audio_languages' - 'subtitle_languages'
                              - 'default_audio_language' - 'default_subtitle_language'
WHERE jsonb_typeof(preferences) = 'object'
  AND preferences ?| ARRAY['audio_languages', 'subtitle_languages', 'default_audio_language', 'default_subtitle_language'];
