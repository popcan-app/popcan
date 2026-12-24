-- +goose Up
ALTER TABLE stash_entries ADD COLUMN version INTEGER NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE stash_entries DROP COLUMN version;
