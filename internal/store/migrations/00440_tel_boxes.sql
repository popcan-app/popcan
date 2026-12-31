-- +goose Up
CREATE TABLE tel_boxes (
  account_id TEXT PRIMARY KEY REFERENCES tel_accounts (id) ON DELETE CASCADE,
  address TEXT NOT NULL,
  certificate TEXT NOT NULL,
  plain INTEGER NOT NULL DEFAULT 0 CHECK (plain IN (0, 1)),
  offered TEXT NOT NULL DEFAULT '',
  numbers TEXT NOT NULL DEFAULT '[]',
  sms INTEGER NOT NULL DEFAULT 0 CHECK (sms IN (0, 1)),
  confirms INTEGER NOT NULL DEFAULT 0 CHECK (confirms IN (0, 1)),
  way TEXT NOT NULL DEFAULT 'phone' CHECK (way IN ('phone', 'code', 'press')),
  code_secret TEXT NOT NULL DEFAULT '',
  failed TEXT NOT NULL DEFAULT '[]',
  created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE tel_box_phones (
  account_id TEXT NOT NULL REFERENCES tel_boxes (account_id) ON DELETE CASCADE,
  number TEXT NOT NULL,
  username TEXT NOT NULL,
  secret_id TEXT NOT NULL DEFAULT '',
  trunk_id TEXT REFERENCES call_trunks (account_id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (account_id, number)
) STRICT;
CREATE UNIQUE INDEX tel_box_phones_trunk ON tel_box_phones (trunk_id) WHERE trunk_id IS NOT NULL;

ALTER TABLE tel_messages ADD COLUMN parts TEXT NOT NULL DEFAULT '';
