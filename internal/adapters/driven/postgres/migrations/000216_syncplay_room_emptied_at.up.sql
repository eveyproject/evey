-- When a room lost its last member. The janitor counts an empty room's age
-- from this moment, so a room emptied by a disconnect keeps its grace even
-- when the server restarted and lost the grace timer. Rooms already empty
-- start their count now.
ALTER TABLE syncplay_rooms ADD COLUMN IF NOT EXISTS emptied_at TIMESTAMPTZ;

UPDATE syncplay_rooms SET emptied_at = NOW()
 WHERE jsonb_array_length(CASE WHEN jsonb_typeof(members) = 'array' THEN members ELSE '[]'::jsonb END) = 0;
