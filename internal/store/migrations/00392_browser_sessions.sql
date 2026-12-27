-- +goose Up
CREATE TABLE browser_sessions (
  profile TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  run TEXT NOT NULL DEFAULT '',
  maker_kind TEXT NOT NULL,
  maker_id TEXT NOT NULL,
  maker_name TEXT NOT NULL,
  keep INTEGER NOT NULL,
  by_owner INTEGER NOT NULL DEFAULT 0,
  removing INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  used_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX browser_sessions_name ON browser_sessions (name, run) WHERE removing = 0;
