-- +goose Up
ALTER TABLE backup_plans ADD COLUMN sound INTEGER NOT NULL DEFAULT 0;
CREATE TABLE backup_parts (
  id TEXT PRIMARY KEY,
  backup_id TEXT NOT NULL,
  place TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  what TEXT NOT NULL,
  state TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  kept_bytes INTEGER NOT NULL DEFAULT 0,
  kept_until INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX backup_parts_one ON backup_parts (1) WHERE state IN ('looking', 'keeping', 'putting', 'undoing');
