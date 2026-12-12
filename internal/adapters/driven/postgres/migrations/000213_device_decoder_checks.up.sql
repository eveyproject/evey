-- The audio codecs a device's own decoder passed its launch check for, per
-- user and device, as the app reports them. The server completes a stream
-- negotiation sent before that check ended with them: an AC-3 title then
-- plays as it is instead of being transcoded, or failing on a device that
-- would have played it.
--
-- Kept in memory alone, they were lost with every restart, and the first
-- title each device opened afterwards was decided on the baseline alone.
-- A failed check or a decoder that broke down deletes its row.
CREATE TABLE IF NOT EXISTS device_decoder_checks (
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device     TEXT NOT NULL,
    codecs     TEXT NOT NULL,
    checked_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, device)
);
