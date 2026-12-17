-- +goose Up
CREATE TABLE app_faces (
  app TEXT PRIMARY KEY,
  package TEXT NOT NULL,
  user INTEGER NOT NULL DEFAULT 0,
  label TEXT NOT NULL DEFAULT '',
  version_code INTEGER NOT NULL DEFAULT 0,
  version_name TEXT NOT NULL DEFAULT '',
  signers TEXT NOT NULL DEFAULT '[]',
  installer TEXT NOT NULL DEFAULT '',
  system INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 1,
  installed_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0,
  colour TEXT NOT NULL DEFAULT '',
  colour_code INTEGER NOT NULL DEFAULT -1
);

-- +goose Down
DROP TABLE app_faces;
