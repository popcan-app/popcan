-- +goose Up
CREATE TABLE agent_connections (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  provider TEXT NOT NULL,
  model TEXT NOT NULL,
  base_url TEXT NOT NULL DEFAULT '',
  secret_id TEXT NOT NULL DEFAULT '',
  is_default INTEGER NOT NULL DEFAULT 0,
  tested_at INTEGER NOT NULL DEFAULT 0,
  test_ok INTEGER NOT NULL DEFAULT 0,
  test_error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
ALTER TABLE agent_chats ADD COLUMN connection TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE agent_chats DROP COLUMN connection;
DROP TABLE agent_connections;
