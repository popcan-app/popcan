-- +goose Up
ALTER TABLE widgets ADD COLUMN face TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE widgets DROP COLUMN face;
