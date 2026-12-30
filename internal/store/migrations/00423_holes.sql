-- +goose Up
CREATE TABLE holes_answers (
  ecosystem TEXT NOT NULL,
  name TEXT NOT NULL,
  version TEXT NOT NULL,
  found TEXT NOT NULL,
  asked_at INTEGER NOT NULL,
  PRIMARY KEY (ecosystem, name, version)
);
CREATE TABLE holes_known (
  id TEXT PRIMARY KEY,
  modified TEXT NOT NULL,
  doc TEXT NOT NULL
);
CREATE TABLE holes_things (
  kind TEXT NOT NULL,
  id TEXT NOT NULL,
  told TEXT NOT NULL DEFAULT '[]',
  away TEXT NOT NULL DEFAULT '[]',
  chat TEXT NOT NULL DEFAULT '',
  given_at INTEGER NOT NULL DEFAULT 0,
  noticed_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (kind, id)
);
CREATE TABLE holes_state (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  checked_at INTEGER NOT NULL DEFAULT 0,
  tried_at INTEGER NOT NULL DEFAULT 0,
  problem TEXT NOT NULL DEFAULT '',
  attacked TEXT NOT NULL DEFAULT '[]',
  attacks_at INTEGER NOT NULL DEFAULT 0
);
INSERT INTO holes_state (id) VALUES (1);
ALTER TABLE public_pages ADD COLUMN packages TEXT NOT NULL DEFAULT '[]';
ALTER TABLE published_pages ADD COLUMN packages TEXT NOT NULL DEFAULT '[]';
