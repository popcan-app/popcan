-- +goose Up
ALTER TABLE server_apps ADD COLUMN port INTEGER NOT NULL DEFAULT 0;
ALTER TABLE server_apps ADD COLUMN card_seen_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE server_apps ADD COLUMN inner_host TEXT NOT NULL DEFAULT '';
ALTER TABLE server_apps ADD COLUMN address TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX server_apps_port ON server_apps (port) WHERE port > 0;

CREATE TABLE door_cookies (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  PRIMARY KEY (app, name)
);

CREATE TABLE door_key (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  key TEXT NOT NULL
);
