-- +goose Up
CREATE TABLE stats_state (
  slot INTEGER PRIMARY KEY CHECK (slot = 1),
  instance TEXT NOT NULL,
  seq INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 1,
  began_at INTEGER NOT NULL,
  next_at INTEGER NOT NULL DEFAULT 0,
  erase_asked_at INTEGER NOT NULL DEFAULT 0,
  erased_at INTEGER NOT NULL DEFAULT 0,
  signed_at INTEGER NOT NULL DEFAULT 0,
  hold_until INTEGER NOT NULL DEFAULT 0,
  pop_id TEXT NOT NULL DEFAULT '',
  stopped_for TEXT NOT NULL DEFAULT '',
  boot TEXT NOT NULL DEFAULT ''
);

CREATE TABLE stats_totals (
  day TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('counter', 'gauge', 'model')),
  name TEXT NOT NULL,
  total INTEGER NOT NULL,
  sent INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, kind, name)
) WITHOUT ROWID;

CREATE TABLE stats_once (
  name TEXT PRIMARY KEY,
  day TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE stats_batches (
  seq INTEGER PRIMARY KEY,
  body BLOB NOT NULL,
  made_at INTEGER NOT NULL,
  sent_at INTEGER NOT NULL DEFAULT 0,
  tried_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE stats_owed (
  pop_id TEXT PRIMARY KEY,
  asked_at INTEGER NOT NULL,
  last_seq INTEGER NOT NULL,
  fails INTEGER NOT NULL DEFAULT 0,
  hold_until INTEGER NOT NULL DEFAULT 0
);
