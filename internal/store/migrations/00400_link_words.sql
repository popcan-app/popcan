-- +goose Up
ALTER TABLE link_identity ADD COLUMN words_kept_at INTEGER NOT NULL DEFAULT 0;
