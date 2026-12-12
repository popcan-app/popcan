-- +goose Up
CREATE TABLE notification_seen (
  device_id TEXT NOT NULL,
  key TEXT NOT NULL,
  hash BLOB NOT NULL,
  seen_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, key)
);
CREATE INDEX notification_seen_at ON notification_seen (seen_at);
ALTER TABLE inbox_items ADD COLUMN stale_at INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE inbox_items DROP COLUMN stale_at;
DROP TABLE notification_seen;
