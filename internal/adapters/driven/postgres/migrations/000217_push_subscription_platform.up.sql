-- The push service a subscription ends at when it is not a browser ('apns'
-- for a relay to APNs), so the sender can size the message for it. Empty for
-- every existing subscription: they keep the standard record size.
ALTER TABLE push_subscriptions ADD COLUMN IF NOT EXISTS platform TEXT NOT NULL DEFAULT '';
