-- +goose Up
CREATE TABLE mcp_services (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  tools TEXT NOT NULL,
  per_minute INTEGER NOT NULL,
  per_day INTEGER NOT NULL,
  sends_per_day INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE mcp_service_keys (
  id TEXT PRIMARY KEY,
  service TEXT NOT NULL REFERENCES mcp_services (id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  key_hash TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL DEFAULT 0,
  last_used_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX mcp_service_keys_service ON mcp_service_keys (service);
CREATE TABLE list_calls (
  list TEXT NOT NULL,
  day INTEGER NOT NULL,
  calls INTEGER NOT NULL,
  PRIMARY KEY (list, day)
) WITHOUT ROWID;

-- +goose Down
DROP TABLE list_calls;
DROP TABLE mcp_service_keys;
DROP TABLE mcp_services;
