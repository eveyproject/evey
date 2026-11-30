ALTER TABLE automation_deliveries
    DROP COLUMN IF EXISTS attempts,
    DROP COLUMN IF EXISTS outcome;

DROP TABLE IF EXISTS automation_queue;
