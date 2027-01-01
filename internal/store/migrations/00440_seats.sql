-- +goose Up
-- seat is the disk the folders of an app lie on, empty for the one its server starts from. In ways_back it is that of the
-- side that was left.
ALTER TABLE server_apps ADD COLUMN seat TEXT NOT NULL DEFAULT '';
ALTER TABLE ways_back ADD COLUMN seat TEXT NOT NULL DEFAULT '';

-- The storage this one takes everything over from, until that one is removed.
ALTER TABLE storage_places ADD COLUMN follows TEXT NOT NULL DEFAULT '';
