-- +goose Up
ALTER TABLE agent_chats ADD COLUMN app TEXT NOT NULL DEFAULT '';
ALTER TABLE server_apps ADD COLUMN known_changed_at INTEGER NOT NULL DEFAULT 0;
CREATE TABLE server_app_setups (
  app TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('install', 'further')),
  chat TEXT NOT NULL DEFAULT '',
  told_job TEXT NOT NULL DEFAULT '',
  rounds INTEGER NOT NULL DEFAULT 0,
  refused INTEGER NOT NULL DEFAULT 0 CHECK (refused IN (0, 1)),
  began_at INTEGER NOT NULL,
  ended_at INTEGER NOT NULL DEFAULT 0,
  report TEXT NOT NULL DEFAULT '',
  guide TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE TABLE server_app_recipes (
  app TEXT PRIMARY KEY,
  recipe TEXT NOT NULL,
  page TEXT NOT NULL,
  frame TEXT NOT NULL DEFAULT '' CHECK (frame IN ('', 'likely', 'no')),
  by TEXT NOT NULL,
  worked_at INTEGER NOT NULL
) STRICT;
