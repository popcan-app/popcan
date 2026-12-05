-- +goose Up
CREATE TABLE mail_accounts (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  address TEXT NOT NULL,
  kind TEXT NOT NULL,
  accent TEXT NOT NULL DEFAULT 'primary',
  imap TEXT NOT NULL DEFAULT '{}',
  smtp TEXT NOT NULL DEFAULT '{}',
  secret_id TEXT NOT NULL DEFAULT '',
  smtp_secret_id TEXT NOT NULL DEFAULT '',
  hook_provider TEXT NOT NULL DEFAULT '',
  hook_id TEXT NOT NULL DEFAULT '',
  hook_secret_id TEXT NOT NULL DEFAULT '',
  display_name TEXT NOT NULL DEFAULT '',
  signature TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  error TEXT NOT NULL DEFAULT '',
  synced_at INTEGER NOT NULL DEFAULT 0,
  uid_validity INTEGER NOT NULL DEFAULT 0,
  last_uid INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX mail_accounts_hook ON mail_accounts (hook_id) WHERE hook_id != '';

CREATE TABLE mail_messages (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES mail_accounts (id) ON DELETE CASCADE,
  folder TEXT NOT NULL DEFAULT 'inbox',
  message_id TEXT NOT NULL DEFAULT '',
  in_reply_to TEXT NOT NULL DEFAULT '',
  refs TEXT NOT NULL DEFAULT '[]',
  from_name TEXT NOT NULL DEFAULT '',
  from_addr TEXT NOT NULL DEFAULT '',
  reply_to TEXT NOT NULL DEFAULT '',
  to_addrs TEXT NOT NULL DEFAULT '[]',
  cc_addrs TEXT NOT NULL DEFAULT '[]',
  subject TEXT NOT NULL DEFAULT '',
  preview TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  html INTEGER NOT NULL DEFAULT 0,
  attachments INTEGER NOT NULL DEFAULT 0,
  code TEXT NOT NULL DEFAULT '',
  lure INTEGER NOT NULL DEFAULT 0,
  search TEXT NOT NULL DEFAULT '',
  unread INTEGER NOT NULL DEFAULT 1,
  source TEXT NOT NULL DEFAULT 'imap',
  raw BLOB,
  at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX mail_messages_folder ON mail_messages (folder, at DESC, id DESC);
CREATE INDEX mail_messages_account ON mail_messages (account_id, folder, at DESC, id DESC);
CREATE UNIQUE INDEX mail_messages_dedupe ON mail_messages (account_id, message_id) WHERE message_id != '';

-- +goose Down
DROP TABLE mail_messages;
DROP TABLE mail_accounts;
