-- +goose Up
CREATE TABLE saved_files (
  profile INTEGER NOT NULL,
  path TEXT NOT NULL,
  id INTEGER NOT NULL,
  app TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('print', 'download', 'saved')),
  name TEXT NOT NULL,
  type TEXT NOT NULL,
  size INTEGER NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (profile, path)
);
CREATE INDEX saved_files_at ON saved_files (at);

CREATE TABLE saved_files_heard (
  slot INTEGER PRIMARY KEY CHECK (slot = 1),
  last INTEGER NOT NULL
);
