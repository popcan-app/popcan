-- +goose Up
CREATE TABLE blocklists (
  id TEXT PRIMARY KEY,
  sha256 TEXT NOT NULL DEFAULT '',
  domains INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE blocklists;
