-- +goose Up
ALTER TABLE app_events ADD COLUMN started_by TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE app_events DROP COLUMN started_by;
