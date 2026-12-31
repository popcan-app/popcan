-- +goose Up
ALTER TABLE inbox_items ADD COLUMN push TEXT NOT NULL DEFAULT '';
ALTER TABLE inbox_items ADD COLUMN pushed INTEGER NOT NULL DEFAULT 0;
CREATE INDEX inbox_items_push ON inbox_items (created_at) WHERE push != '' AND pushed = 0;

CREATE TABLE push_key (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  secret TEXT NOT NULL,
  public_key TEXT NOT NULL
) STRICT;

CREATE TABLE push_devices (
  id TEXT PRIMARY KEY,
  endpoint TEXT NOT NULL UNIQUE,
  public_key BLOB NOT NULL,
  secret BLOB NOT NULL,
  user_agent TEXT NOT NULL,
  -- Whether the words of a notice are shown there.
  words INTEGER NOT NULL DEFAULT 0 CHECK (words IN (0, 1)),
  session TEXT NOT NULL,
  session_ends INTEGER NOT NULL,
  trouble TEXT NOT NULL DEFAULT '' CHECK (trouble IN ('', 'refused', 'unreached')),
  last_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE push_notes (
  device TEXT NOT NULL REFERENCES push_devices (id) ON DELETE CASCADE,
  tag TEXT NOT NULL,
  item TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('wait', 'shown', 'over')),
  -- Counts what happened to the note, so that a late answer of a push service changes nothing newer.
  turn INTEGER NOT NULL DEFAULT 1,
  tries INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL,
  until INTEGER NOT NULL,
  PRIMARY KEY (device, tag)
) STRICT;
CREATE INDEX push_notes_due ON push_notes (next_at) WHERE state != 'shown';
CREATE INDEX push_notes_item ON push_notes (item);
