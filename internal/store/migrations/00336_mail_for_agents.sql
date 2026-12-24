-- +goose Up
ALTER TABLE signals ADD COLUMN chat TEXT NOT NULL DEFAULT '';
ALTER TABLE signals ADD COLUMN link_risk TEXT NOT NULL DEFAULT '';
ALTER TABLE signals ADD COLUMN opened_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE signals ADD COLUMN strayed TEXT NOT NULL DEFAULT '';
ALTER TABLE signals ADD COLUMN ask TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_messages ADD COLUMN agent_search TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_accounts ADD COLUMN junk_at INTEGER NOT NULL DEFAULT 0;
DELETE FROM signals;
DELETE FROM mail_folders WHERE folder != 'INBOX';
INSERT INTO mail_folders (account_id, folder, target) SELECT id, 'INBOX', 'inbox' FROM mail_accounts WHERE kind = 'imap' ON CONFLICT DO NOTHING;
CREATE INDEX mail_messages_created ON mail_messages (created_at);

-- +goose Down
DROP INDEX mail_messages_created;
ALTER TABLE mail_accounts DROP COLUMN junk_at;
ALTER TABLE mail_messages DROP COLUMN agent_search;
ALTER TABLE signals DROP COLUMN ask;
ALTER TABLE signals DROP COLUMN strayed;
ALTER TABLE signals DROP COLUMN opened_at;
ALTER TABLE signals DROP COLUMN link_risk;
ALTER TABLE signals DROP COLUMN chat;
