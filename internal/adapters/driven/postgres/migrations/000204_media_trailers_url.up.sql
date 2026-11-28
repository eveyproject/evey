-- A trailer no known site + key describes (a provider hosting its own
-- video) carries a direct https link instead.
ALTER TABLE media_trailers ADD COLUMN url TEXT NOT NULL DEFAULT '';
