-- The durable send queue of the automations: a send survives a restart, and
-- a send that may have reached the tool is never repeated by the restart.
CREATE TABLE IF NOT EXISTS automation_queue (
    -- The delivery id, sent to the tool as X-Evey-Delivery at every attempt.
    id              TEXT PRIMARY KEY,
    automation_id   TEXT NOT NULL REFERENCES automations(id) ON DELETE CASCADE,
    event           TEXT NOT NULL,
    request_id      TEXT NOT NULL DEFAULT '',
    -- Kept as text, byte for byte: the webhook body is built from it.
    payload         TEXT NOT NULL DEFAULT '',
    vars            TEXT NOT NULL DEFAULT '{}',
    -- pending: waits for next_attempt_at; sending: claimed, not connected;
    -- sent: connected, the request may have reached the tool; held: ended
    -- without a delivery, kept for a manual resend.
    state           TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sending', 'sent', 'held')),
    attempts        INT NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_automation_queue_due
    ON automation_queue (state, next_attempt_at);

ALTER TABLE automation_deliveries
    ADD COLUMN IF NOT EXISTS outcome  TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS attempts INT NOT NULL DEFAULT 0;
