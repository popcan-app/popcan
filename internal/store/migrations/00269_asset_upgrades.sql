-- +goose Up
ALTER TABLE assets ADD COLUMN upgrade TEXT NOT NULL DEFAULT '';
ALTER TABLE assets ADD COLUMN upgraded_from_width INTEGER NOT NULL DEFAULT 0;
ALTER TABLE assets ADD COLUMN upgraded_from_height INTEGER NOT NULL DEFAULT 0;

CREATE TABLE app_image_index (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  path TEXT NOT NULL,
  size INTEGER NOT NULL,
  mtime INTEGER NOT NULL,
  format TEXT NOT NULL,
  width INTEGER NOT NULL,
  height INTEGER NOT NULL,
  start INTEGER NOT NULL,
  hashes BLOB,
  PRIMARY KEY (device, package, path)
);

CREATE TABLE app_image_scans (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  listed_at INTEGER NOT NULL,
  full_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);

-- +goose Down
DROP TABLE app_image_scans;
DROP TABLE app_image_index;
ALTER TABLE assets DROP COLUMN upgraded_from_height;
ALTER TABLE assets DROP COLUMN upgraded_from_width;
ALTER TABLE assets DROP COLUMN upgrade;
