-- +goose Up
CREATE TABLE inbox_device_mutes (
  device_id TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE inbox_device_mutes;
