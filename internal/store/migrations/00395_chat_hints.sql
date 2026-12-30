-- +goose Up
ALTER TABLE agent_chats ADD COLUMN title_by TEXT NOT NULL DEFAULT 'first';
ALTER TABLE agent_chats ADD COLUMN title_tries INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_chats ADD COLUMN replies TEXT NOT NULL DEFAULT '[]';
ALTER TABLE agent_chats ADD COLUMN replies_seq INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_chats ADD COLUMN next_message TEXT NOT NULL DEFAULT '';
UPDATE owner_asks SET told = 1 WHERE kind = 'question' AND unattended = 0 AND run = '' AND chat != '' AND status != 'pending';
