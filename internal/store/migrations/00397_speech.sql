-- +goose Up
CREATE TABLE speech_program (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  image TEXT NOT NULL DEFAULT '',
  list BLOB NOT NULL DEFAULT x'',
  newest_version TEXT NOT NULL DEFAULT '',
  newest_image TEXT NOT NULL DEFAULT '',
  checked_at INTEGER NOT NULL DEFAULT 0
);
INSERT INTO speech_program (id) VALUES (1);
CREATE TABLE speech_languages (
  code TEXT PRIMARY KEY,
  understood INTEGER NOT NULL,
  voice TEXT NOT NULL,
  added_at INTEGER NOT NULL
);
CREATE TABLE speech_terms (
  sha256 TEXT PRIMARY KEY,
  accepted_at INTEGER NOT NULL
);
CREATE TABLE speech_jobs (
  id TEXT PRIMARY KEY,
  job TEXT NOT NULL,
  choices TEXT NOT NULL,
  open INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
