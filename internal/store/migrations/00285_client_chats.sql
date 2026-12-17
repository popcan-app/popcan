-- +goose Up
ALTER TABLE agent_chats ADD COLUMN token_id TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_chats ADD COLUMN client TEXT NOT NULL DEFAULT '';
CREATE INDEX agent_chats_token ON agent_chats (token_id, updated_at) WHERE token_id != '';

-- +goose Down
DROP INDEX agent_chats_token;
ALTER TABLE agent_chats DROP COLUMN client;
ALTER TABLE agent_chats DROP COLUMN token_id;
