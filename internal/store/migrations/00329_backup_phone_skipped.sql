-- +goose Up
ALTER TABLE backups ADD COLUMN phone_skipped TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE backups DROP COLUMN phone_skipped;
