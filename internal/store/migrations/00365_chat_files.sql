-- +goose Up
CREATE TABLE agent_files (
  id TEXT PRIMARY KEY,
  chat_id TEXT REFERENCES agent_chats (id) ON DELETE CASCADE,
  uploader TEXT NOT NULL,
  name TEXT NOT NULL,
  mime TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('picture', 'text', 'other')),
  size INTEGER NOT NULL,
  picture_mime TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  picture BLOB,
  data BLOB NOT NULL
);
CREATE INDEX agent_files_chat ON agent_files (chat_id, size);
CREATE INDEX agent_files_unsent ON agent_files (uploader, created_at) WHERE chat_id IS NULL;

-- +goose Down
DROP TABLE agent_files;
