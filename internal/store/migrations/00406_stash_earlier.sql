-- +goose Up
CREATE TABLE stash_earlier (
  n INTEGER PRIMARY KEY AUTOINCREMENT,
  id TEXT NOT NULL UNIQUE,
  entry_id TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  actor_kind TEXT NOT NULL,
  actor TEXT NOT NULL DEFAULT '',
  setter TEXT NOT NULL DEFAULT '',
  sealed BLOB NOT NULL
);
CREATE INDEX stash_earlier_entry ON stash_earlier (entry_id, n DESC);
