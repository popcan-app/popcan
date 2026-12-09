-- +goose Up
ALTER TABLE calendar_events ADD COLUMN device_name TEXT NOT NULL DEFAULT '';
ALTER TABLE calendar_events ADD COLUMN local_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE calendar_events DROP COLUMN local_id;
ALTER TABLE calendar_events DROP COLUMN device_name;
