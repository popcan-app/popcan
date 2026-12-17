-- +goose Up
ALTER TABLE backups ADD COLUMN contents TEXT NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE backups DROP COLUMN contents;
