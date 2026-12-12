-- The slots a plugin fills with a server-driven UI surface, from its manifest
-- (sdui): [{"slot": "home.section"}]. NULL for a plugin that declares none.
ALTER TABLE plugins ADD COLUMN IF NOT EXISTS sdui JSONB;
