-- +goose Up
ALTER TABLE agent_chats ADD COLUMN cached_tokens INTEGER NOT NULL DEFAULT 0;
