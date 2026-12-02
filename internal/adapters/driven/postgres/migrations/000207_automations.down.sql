ALTER TABLE media_requests
    DROP COLUMN IF EXISTS automation_id,
    DROP COLUMN IF EXISTS automation_name,
    DROP COLUMN IF EXISTS automation_status_code,
    DROP COLUMN IF EXISTS automation_error,
    DROP COLUMN IF EXISTS automation_sent_at,
    DROP COLUMN IF EXISTS available_at,
    DROP COLUMN IF EXISTS media_item_id;

UPDATE media_requests SET status = 'approved' WHERE status = 'available';

DROP TABLE IF EXISTS automation_deliveries;
DROP TABLE IF EXISTS automations;
