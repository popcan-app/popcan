-- +goose Up
CREATE TABLE alias_service (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  service TEXT NOT NULL,
  secret TEXT NOT NULL,
  domain TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);

CREATE TABLE alias_sites (
  site TEXT PRIMARY KEY,
  address TEXT NOT NULL,
  service TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

DROP INDEX mail_messages_alias;
ALTER TABLE mail_messages DROP COLUMN alias_id;
ALTER TABLE mail_messages DROP COLUMN leak;
DROP TABLE mail_alias_senders;
DROP TABLE mail_aliases;
DROP TABLE mail_drops;
DROP TABLE mail_blocked;
DELETE FROM settings WHERE key IN ('mail.aliasDomains', 'mail.aliasNaming', 'mail.aliasPerSignup', 'mail.aliasLeaks', 'mail.aliasMailbox', 'mail.smtpListen');

-- +goose Down
DROP TABLE alias_sites;
DROP TABLE alias_service;
CREATE TABLE mail_blocked (
  sender TEXT PRIMARY KEY,
  hits INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE TABLE mail_drops (
  day INTEGER PRIMARY KEY,
  blocked INTEGER NOT NULL DEFAULT 0
);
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
ALTER TABLE mail_messages ADD COLUMN alias_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_messages ADD COLUMN leak INTEGER NOT NULL DEFAULT 0;
CREATE INDEX mail_messages_alias ON mail_messages (alias_id, at DESC, id DESC) WHERE alias_id != '';
