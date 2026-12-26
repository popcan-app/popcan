-- +goose Up
CREATE TABLE ways_back (
  job TEXT PRIMARY KEY,
  thing TEXT NOT NULL,
  kind TEXT NOT NULL,
  machine TEXT NOT NULL,
  placement INTEGER NOT NULL,
  plan TEXT NOT NULL DEFAULT '',
  copy TEXT NOT NULL DEFAULT '',
  left_at INTEGER NOT NULL,
  delete_at INTEGER NOT NULL
);
CREATE INDEX ways_back_thing ON ways_back (thing, left_at);
CREATE INDEX ways_back_due ON ways_back (delete_at);

CREATE TABLE server_app_versions (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  service TEXT NOT NULL,
  tag TEXT NOT NULL DEFAULT '',
  digest TEXT NOT NULL DEFAULT '',
  code TEXT NOT NULL DEFAULT '',
  looked_at INTEGER NOT NULL,
  PRIMARY KEY (app, service)
);

ALTER TABLE devices ADD COLUMN placed_last INTEGER NOT NULL DEFAULT 0;
