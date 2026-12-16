ALTER TABLE plugins
    DROP COLUMN IF EXISTS ui_mode,
    DROP COLUMN IF EXISTS preferred_ui;
