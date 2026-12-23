-- +goose Up
ALTER TABLE repairs ADD COLUMN settled INTEGER NOT NULL DEFAULT 0;
UPDATE repairs SET settled = 1 WHERE status IN ('fixed', 'declined');

-- +goose Down
ALTER TABLE repairs DROP COLUMN settled;
