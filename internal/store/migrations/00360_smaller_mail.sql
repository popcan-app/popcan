-- +goose Up
DELETE FROM settings WHERE key IN ('mail.keep', 'mail.remoteImages', 'mail.checkEvery');

DELETE FROM stash_entries WHERE own = 1 AND id IN (
  SELECT hook_secret_id FROM mail_accounts WHERE hook_secret_id != ''
  UNION SELECT secret_id FROM mail_accounts WHERE kind != 'imap' AND secret_id != ''
  UNION SELECT smtp_secret_id FROM mail_accounts WHERE kind != 'imap' AND smtp_secret_id != ''
);
DELETE FROM mail_outbox WHERE account_id IN (SELECT id FROM mail_accounts WHERE kind != 'imap');
DELETE FROM mail_messages WHERE folder NOT IN ('inbox', 'archive') OR account_id IN (SELECT id FROM mail_accounts WHERE kind != 'imap');
DELETE FROM mail_folders WHERE account_id IN (SELECT id FROM mail_accounts WHERE kind != 'imap');
DELETE FROM mail_accounts WHERE kind != 'imap';

DROP INDEX mail_accounts_hook;
ALTER TABLE mail_accounts DROP COLUMN kind;
ALTER TABLE mail_accounts DROP COLUMN hook_provider;
ALTER TABLE mail_accounts DROP COLUMN hook_id;
ALTER TABLE mail_accounts DROP COLUMN hook_secret_id;
ALTER TABLE mail_accounts DROP COLUMN signature;
ALTER TABLE mail_accounts DROP COLUMN send_as;
ALTER TABLE mail_accounts DROP COLUMN uid_validity;
ALTER TABLE mail_accounts DROP COLUMN last_uid;
UPDATE mail_accounts SET junk_at = 0;

DROP INDEX mail_messages_folder;
DROP INDEX mail_messages_account;
DROP INDEX mail_messages_unread;
DROP INDEX mail_messages_codes;
DROP INDEX mail_messages_at;
ALTER TABLE mail_messages DROP COLUMN folder;
ALTER TABLE mail_messages DROP COLUMN unread;
ALTER TABLE mail_messages DROP COLUMN source;
ALTER TABLE mail_messages DROP COLUMN raw;
ALTER TABLE mail_messages DROP COLUMN html;
ALTER TABLE mail_messages DROP COLUMN in_reply_to;
ALTER TABLE mail_messages DROP COLUMN receipt;
ALTER TABLE mail_messages DROP COLUMN images;
ALTER TABLE mail_messages ADD COLUMN junk INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_messages ADD COLUMN link TEXT NOT NULL DEFAULT '';
CREATE INDEX mail_messages_at ON mail_messages (at DESC, id DESC);
CREATE INDEX mail_messages_account ON mail_messages (account_id, at DESC, id DESC);
CREATE INDEX mail_messages_codes ON mail_messages (created_at DESC, id DESC) WHERE code != '' AND junk = 0;

ALTER TABLE mail_folders DROP COLUMN target;
ALTER TABLE mail_folders ADD COLUMN junk INTEGER NOT NULL DEFAULT 0;
UPDATE mail_folders SET junk = 1 WHERE folder != 'INBOX';

ALTER TABLE mail_outbox DROP COLUMN sent_id;

-- +goose Down
ALTER TABLE mail_outbox ADD COLUMN sent_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_folders ADD COLUMN target TEXT NOT NULL DEFAULT 'inbox';
UPDATE mail_folders SET target = 'trash' WHERE junk = 1;
ALTER TABLE mail_folders DROP COLUMN junk;
DROP INDEX mail_messages_at;
DROP INDEX mail_messages_account;
DROP INDEX mail_messages_codes;
ALTER TABLE mail_messages ADD COLUMN images TEXT NOT NULL DEFAULT '[]';
ALTER TABLE mail_messages ADD COLUMN receipt INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_messages ADD COLUMN in_reply_to TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_messages ADD COLUMN html INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_messages ADD COLUMN raw BLOB;
ALTER TABLE mail_messages ADD COLUMN source TEXT NOT NULL DEFAULT 'imap';
ALTER TABLE mail_messages ADD COLUMN unread INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_messages ADD COLUMN folder TEXT NOT NULL DEFAULT 'inbox';
UPDATE mail_messages SET folder = 'trash' WHERE junk = 1;
ALTER TABLE mail_messages DROP COLUMN link;
ALTER TABLE mail_messages DROP COLUMN junk;
CREATE INDEX mail_messages_folder ON mail_messages (folder, at DESC, id DESC);
CREATE INDEX mail_messages_account ON mail_messages (account_id, folder, at DESC, id DESC);
CREATE INDEX mail_messages_at ON mail_messages (at);
CREATE INDEX mail_messages_unread ON mail_messages (folder, account_id) WHERE unread = 1;
CREATE INDEX mail_messages_codes ON mail_messages (folder, code) WHERE code != '';
ALTER TABLE mail_accounts ADD COLUMN last_uid INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_accounts ADD COLUMN uid_validity INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_accounts ADD COLUMN send_as TEXT NOT NULL DEFAULT '[]';
ALTER TABLE mail_accounts ADD COLUMN signature TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_accounts ADD COLUMN hook_secret_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_accounts ADD COLUMN hook_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_accounts ADD COLUMN hook_provider TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_accounts ADD COLUMN kind TEXT NOT NULL DEFAULT 'imap';
CREATE UNIQUE INDEX mail_accounts_hook ON mail_accounts (hook_id) WHERE hook_id != '';
