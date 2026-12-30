-- +goose Up
CREATE TABLE server_apps_away (
  id TEXT PRIMARY KEY,
  app TEXT NOT NULL,
  title TEXT NOT NULL,
  machine TEXT NOT NULL DEFAULT '',
  plan TEXT NOT NULL,
  was TEXT NOT NULL,
  code TEXT NOT NULL DEFAULT '',
  copy TEXT NOT NULL,
  copied_at INTEGER NOT NULL,
  proved INTEGER NOT NULL DEFAULT 0 CHECK (proved IN (0, 1)),
  size INTEGER NOT NULL DEFAULT 0,
  put_at INTEGER NOT NULL,
  days INTEGER NOT NULL DEFAULT 0,
  until INTEGER NOT NULL DEFAULT 0,
  told_at INTEGER NOT NULL DEFAULT 0,
  way TEXT NOT NULL DEFAULT '' CHECK (way IN ('', 'out', 'back')),
  job TEXT NOT NULL DEFAULT '',
  kept TEXT NOT NULL
) STRICT;
CREATE INDEX server_apps_away_app ON server_apps_away (app);
CREATE INDEX server_apps_away_until ON server_apps_away (until) WHERE until > 0;

CREATE TABLE server_app_away_secrets (
  away TEXT NOT NULL REFERENCES server_apps_away (id),
  person TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL,
  secret TEXT NOT NULL,
  PRIMARY KEY (away, person, name)
) STRICT;
