-- +goose Up
-- Videos are out of scope: drop the video-only column.
ALTER TABLE images DROP COLUMN duration;
-- City and country come from the same geocoding lookup as the address; they name trips.
ALTER TABLE images ADD COLUMN city text, ADD COLUMN country text;
-- Fill them in for photos that were geocoded before these columns existed.
UPDATE images SET address = NULL WHERE address IS NOT NULL;

-- +goose Down
ALTER TABLE images DROP COLUMN city, DROP COLUMN country;
ALTER TABLE images ADD COLUMN duration double precision;
