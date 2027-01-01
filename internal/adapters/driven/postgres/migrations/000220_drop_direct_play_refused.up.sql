-- One device's refusal no longer decides for the others: the app that hits it
-- asks again for a remux on its own.
ALTER TABLE media_files DROP COLUMN IF EXISTS direct_play_refused;
