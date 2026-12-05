-- +goose Up
CREATE TABLE contacts (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  sort_key TEXT NOT NULL,
  search TEXT NOT NULL DEFAULT '',
  given TEXT NOT NULL DEFAULT '',
  family TEXT NOT NULL DEFAULT '',
  org TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  birthday TEXT NOT NULL DEFAULT '',
  phones TEXT NOT NULL DEFAULT '[]',
  emails TEXT NOT NULL DEFAULT '[]',
  addresses TEXT NOT NULL DEFAULT '[]',
  favorite INTEGER NOT NULL DEFAULT 0,
  uid TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT 'local',
  device TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX contacts_sort ON contacts (sort_key, id);
CREATE UNIQUE INDEX contacts_uid ON contacts (source, device, uid) WHERE uid != '';

-- +goose Down
DROP TABLE contacts;
