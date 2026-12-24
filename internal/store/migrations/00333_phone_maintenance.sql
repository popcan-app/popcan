-- +goose Up
ALTER TABLE devices ADD COLUMN maintenance TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE devices DROP COLUMN maintenance;
