-- +goose Up
ALTER TABLE mail_accounts ADD COLUMN send_as TEXT NOT NULL DEFAULT '[]';

ALTER TABLE mail_messages ADD COLUMN alias_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_messages ADD COLUMN leak INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_messages ADD COLUMN receipt INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_messages ADD COLUMN images TEXT NOT NULL DEFAULT '[]';
CREATE INDEX mail_messages_alias ON mail_messages (alias_id, at DESC, id DESC) WHERE alias_id != '';
CREATE INDEX mail_messages_at ON mail_messages (at);

CREATE TABLE mail_folders (
  account_id TEXT NOT NULL REFERENCES mail_accounts (id) ON DELETE CASCADE,
  folder TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT 'inbox',
  uid_validity INTEGER NOT NULL DEFAULT 0,
  last_uid INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (account_id, folder)
);
INSERT INTO mail_folders (account_id, folder, target, uid_validity, last_uid)
SELECT id, COALESCE(NULLIF(json_extract(imap, '$.folder'), ''), 'INBOX'), 'inbox', uid_validity, last_uid
FROM mail_accounts WHERE kind = 'imap';

CREATE TABLE mail_aliases (
  id TEXT PRIMARY KEY,
  address TEXT NOT NULL UNIQUE,
  site TEXT NOT NULL DEFAULT '',
  site_domain TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  creator TEXT NOT NULL DEFAULT '',
  creator_kind TEXT NOT NULL DEFAULT 'owner',
  enabled INTEGER NOT NULL DEFAULT 1,
  mails INTEGER NOT NULL DEFAULT 0,
  blocked INTEGER NOT NULL DEFAULT 0,
  last_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE INDEX mail_aliases_created ON mail_aliases (created_at DESC, id DESC);

CREATE TABLE mail_alias_senders (
  alias_id TEXT NOT NULL REFERENCES mail_aliases (id) ON DELETE CASCADE,
  domain TEXT NOT NULL,
  mails INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (alias_id, domain)
);

CREATE TABLE mail_blocked (
  sender TEXT PRIMARY KEY,
  hits INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE mail_drops (
  day INTEGER PRIMARY KEY,
  blocked INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE mail_outbox (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES mail_accounts (id) ON DELETE CASCADE,
  draft TEXT NOT NULL,
  token_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  approval TEXT NOT NULL DEFAULT '',
  sent_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX mail_outbox_created ON mail_outbox (created_at);

-- +goose Down
DROP TABLE mail_outbox;
DROP TABLE mail_drops;
DROP TABLE mail_blocked;
DROP TABLE mail_alias_senders;
DROP TABLE mail_aliases;
DROP TABLE mail_folders;
DROP INDEX mail_messages_at;
DROP INDEX mail_messages_alias;
ALTER TABLE mail_messages DROP COLUMN images;
ALTER TABLE mail_messages DROP COLUMN receipt;
ALTER TABLE mail_messages DROP COLUMN leak;
ALTER TABLE mail_messages DROP COLUMN alias_id;
ALTER TABLE mail_accounts DROP COLUMN send_as;
