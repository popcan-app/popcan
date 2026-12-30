-- +goose Up
ALTER TABLE link_identity ADD COLUMN words_kept_at INTEGER NOT NULL DEFAULT 0;

CREATE TABLE link_statistics (
  slot INTEGER PRIMARY KEY CHECK (slot = 1),
  off_at INTEGER NOT NULL
);
