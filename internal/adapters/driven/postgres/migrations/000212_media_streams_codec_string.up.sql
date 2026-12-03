-- codec_string is the RFC 6381 string of a video track as its own sample
-- entry describes it (profile, tier, level, constraint bytes), read by the
-- prober from the track's configuration record. The copy rung announced a
-- string rebuilt from the stored profile and level, which do not say the
-- tier: a High tier HEVC went out as Main tier.
--
-- The entry name at its head (hvc1 or hev1) is the prober's, not a promise:
-- the master that announces the string writes the name of the entry its own
-- packaging produces.
--
-- Nullable: a row probed before this column, or by a prober that does not
-- read the record, has no string, and the copy rung keeps the one it derives.
ALTER TABLE media_streams
    ADD COLUMN IF NOT EXISTS codec_string TEXT;
