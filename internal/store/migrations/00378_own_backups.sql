-- +goose Up
DELETE FROM backups WHERE device = '';
ALTER TABLE backups DROP COLUMN key_id;
ALTER TABLE backups DROP COLUMN contents;

CREATE TABLE backup_items (
  id TEXT PRIMARY KEY,
  thing TEXT NOT NULL,
  trigger TEXT NOT NULL,
  status TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0,
  size INTEGER NOT NULL DEFAULT 0,
  added INTEGER NOT NULL DEFAULT 0,
  unread INTEGER NOT NULL DEFAULT 0,
  parts TEXT NOT NULL DEFAULT '[]',
  contents TEXT NOT NULL DEFAULT '[]',
  error TEXT NOT NULL DEFAULT '',
  pinned INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX backup_items_created ON backup_items (thing, created_at DESC, id DESC);

CREATE TABLE backup_areas (
  id TEXT PRIMARY KEY,
  thing TEXT NOT NULL,
  place TEXT NOT NULL,
  name TEXT NOT NULL,
  old INTEGER NOT NULL DEFAULT 0,
  hint TEXT NOT NULL DEFAULT '',
  opens_with TEXT NOT NULL DEFAULT '',
  keeps_all INTEGER NOT NULL DEFAULT 0,
  bytes INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  since INTEGER NOT NULL DEFAULT 0,
  last_ok INTEGER NOT NULL DEFAULT 0,
  part INTEGER NOT NULL DEFAULT 0,
  parts_of INTEGER NOT NULL DEFAULT 0,
  checked_at INTEGER NOT NULL DEFAULT 0,
  whole_at INTEGER NOT NULL DEFAULT 0,
  tried_at INTEGER NOT NULL DEFAULT 0,
  tried_id TEXT NOT NULL DEFAULT '',
  tried_error TEXT NOT NULL DEFAULT '',
  pruned_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE (place, name)
);
CREATE UNIQUE INDEX backup_areas_current ON backup_areas (thing, place) WHERE old = 0;

CREATE TABLE backup_spots (
  backup_id TEXT NOT NULL REFERENCES backup_items (id) ON DELETE CASCADE,
  area_id TEXT NOT NULL REFERENCES backup_areas (id) ON DELETE CASCADE,
  snapshot TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (backup_id, area_id)
) WITHOUT ROWID;
CREATE INDEX backup_spots_area ON backup_spots (area_id, state);

CREATE TABLE backup_plans (
  thing TEXT PRIMARY KEY,
  preset TEXT NOT NULL,
  cron TEXT NOT NULL,
  keep_last INTEGER NOT NULL DEFAULT 0,
  keep_daily INTEGER NOT NULL DEFAULT 0,
  keep_weekly INTEGER NOT NULL DEFAULT 0,
  keep_monthly INTEGER NOT NULL DEFAULT 0,
  check_every TEXT NOT NULL DEFAULT '',
  check_parts INTEGER NOT NULL DEFAULT 0,
  trial_every TEXT NOT NULL DEFAULT '',
  places TEXT NOT NULL DEFAULT '[]'
);
