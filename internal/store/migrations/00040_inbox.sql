-- +goose Up
CREATE TABLE inbox_items (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  source TEXT NOT NULL,
  sender TEXT NOT NULL,
  sender_key TEXT NOT NULL,
  task TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  device_id TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL DEFAULT '',
  asker TEXT NOT NULL DEFAULT '',
  grant_key TEXT NOT NULL DEFAULT '',
  nonce TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  details TEXT NOT NULL DEFAULT '',
  options TEXT NOT NULL DEFAULT '[]',
  actions TEXT NOT NULL DEFAULT '[]',
  thread TEXT NOT NULL DEFAULT '[]',
  color TEXT NOT NULL DEFAULT '',
  reply INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'open',
  answer TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL DEFAULT 0,
  read_at INTEGER NOT NULL DEFAULT 0,
  done_at INTEGER NOT NULL DEFAULT 0,
  answered_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX inbox_items_created ON inbox_items (created_at DESC, id DESC);
CREATE INDEX inbox_items_status ON inbox_items (status, expires_at);

CREATE TABLE inbox_mutes (
  sender_key TEXT PRIMARY KEY,
  sender TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE inbox_grants (
  grant_key TEXT PRIMARY KEY,
  sender TEXT NOT NULL,
  title TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE inbox_grants;
DROP TABLE inbox_mutes;
DROP TABLE inbox_items;
