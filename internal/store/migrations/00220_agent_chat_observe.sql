-- +goose Up
ALTER TABLE agent_chats ADD COLUMN observe TEXT NOT NULL DEFAULT 'brief';

-- +goose Down
ALTER TABLE agent_chats DROP COLUMN observe;
