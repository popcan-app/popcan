-- +goose Up
CREATE TABLE codes (
  id TEXT PRIMARY KEY,
  code TEXT NOT NULL,
  source TEXT NOT NULL,
  ref TEXT NOT NULL,
  sender TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  device_id TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX codes_ref ON codes (source, ref);
CREATE INDEX codes_expires ON codes (expires_at);

-- +goose Down
DROP TABLE codes;
