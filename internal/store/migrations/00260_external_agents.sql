-- +goose Up
ALTER TABLE agent_connections ADD COLUMN kind TEXT NOT NULL DEFAULT 'model';
ALTER TABLE agent_chats ADD COLUMN session TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_chats ADD COLUMN session_connection TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_chats ADD COLUMN session_seq INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usage ADD COLUMN plan_tokens INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE usage DROP COLUMN plan_tokens;
ALTER TABLE agent_chats DROP COLUMN session_seq;
ALTER TABLE agent_chats DROP COLUMN session_connection;
ALTER TABLE agent_chats DROP COLUMN session;
ALTER TABLE agent_connections DROP COLUMN kind;
