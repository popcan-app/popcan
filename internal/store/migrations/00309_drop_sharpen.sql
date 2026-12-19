-- +goose Up
DROP TABLE app_image_scans;
DROP TABLE app_image_index;
ALTER TABLE assets DROP COLUMN upgrade_matcher;
ALTER TABLE assets DROP COLUMN upgraded_from_height;
ALTER TABLE assets DROP COLUMN upgraded_from_width;
ALTER TABLE assets DROP COLUMN upgrade;

-- +goose Down
ALTER TABLE assets ADD COLUMN upgrade TEXT NOT NULL DEFAULT '';
ALTER TABLE assets ADD COLUMN upgraded_from_width INTEGER NOT NULL DEFAULT 0;
ALTER TABLE assets ADD COLUMN upgraded_from_height INTEGER NOT NULL DEFAULT 0;
ALTER TABLE assets ADD COLUMN upgrade_matcher INTEGER NOT NULL DEFAULT 0;

CREATE TABLE app_image_index (
  package TEXT NOT NULL,
  user_id INTEGER NOT NULL DEFAULT 0,
  path TEXT NOT NULL,
  size INTEGER NOT NULL,
  mtime INTEGER NOT NULL,
  format TEXT NOT NULL,
  width INTEGER NOT NULL,
  height INTEGER NOT NULL,
  start INTEGER NOT NULL,
  hashes BLOB,
  PRIMARY KEY (package, user_id, path)
);

CREATE TABLE app_image_scans (
  package TEXT NOT NULL,
  user_id INTEGER NOT NULL DEFAULT 0,
  listed_at INTEGER NOT NULL,
  full_at INTEGER NOT NULL,
  PRIMARY KEY (package, user_id)
);
