-- The previous code shows the columns under the same keys: copying them back
-- into preferences restores what its settings pages read. The single-code keys
-- of older apps are not restored, the columns carry their value.
UPDATE profiles
SET preferences = (CASE WHEN jsonb_typeof(preferences) = 'object' THEN preferences ELSE '{}'::jsonb END)
    || jsonb_strip_nulls(jsonb_build_object(
        'audio_languages', NULLIF(array_to_string(audio_languages, ','), ''),
        'subtitle_languages', NULLIF(array_to_string(subtitle_languages, ','), '')))
WHERE cardinality(audio_languages) > 0 OR cardinality(subtitle_languages) > 0;
