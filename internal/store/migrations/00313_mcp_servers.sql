-- +goose Up
CREATE TABLE mcp_servers (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  url TEXT NOT NULL,
  auth TEXT NOT NULL,
  secret_id TEXT NOT NULL DEFAULT '',
  private INTEGER NOT NULL DEFAULT 0,
  reach TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  checked_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE mcp_server_tools (
  server_id TEXT NOT NULL REFERENCES mcp_servers (id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  description TEXT NOT NULL,
  schema TEXT NOT NULL,
  hash TEXT NOT NULL,
  approved_hash TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 0,
  mutates INTEGER NOT NULL DEFAULT 1,
  ask INTEGER NOT NULL DEFAULT 1,
  PRIMARY KEY (server_id, name)
);

-- +goose Down
DROP TABLE mcp_server_tools;
DROP TABLE mcp_servers;
